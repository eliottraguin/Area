# Deployment guide

AREA runs on one VPS with Docker Compose: `compose.yaml` plus the
`compose.prod.yaml` override. The VPS never builds anything. It pulls the
images CI published to GHCR for one commit, and Caddy (in the `web` image)
serves the site over HTTPS with a certificate it obtains automatically.

| What | Where |
| --- | --- |
| Web client | `https://<domain>/` |
| API | `https://<domain>/api` (Caddy strips `/api`) |
| Android server address | `https://<domain>/api`, in the `AREA_PUBLIC_API_URL` repository variable |

## How a deployment happens

Every push to main that passes CI is deployed by the
[Deploy workflow](../../.github/workflows/deploy.yml), without manual steps:

1. CI publishes `ghcr.io/eliottraguin/area-server` and `area-web` tagged with
   the commit SHA;
2. Deploy uploads the configuration (the `AREA_ENV_FILE` secret) and runs
   [`scripts/deploy.sh`](../../scripts/deploy.sh) on the VPS over SSH: it
   checks out that commit, pulls its images and starts them with
   `docker compose up --wait`, which fails if a service is unhealthy or the
   migration fails;
3. [`scripts/deploy-check.sh`](../../scripts/deploy-check.sh) checks the
   product from outside: web client over HTTPS, `/api/version` reporting the
   deployed commit, `/api/health` green within one second, a non-empty
   catalogue;
4. only when step 3 passes is the commit promoted as the *last good* one,
   with a copy of the configuration it ran with;
5. if step 2 or 3 fails and a last good commit exists, its configuration is
   restored, it is redeployed and checked, and the run fails, so the failure is
   visible on main.

The very first deployment has no last good commit: if it fails, the run fails
without rolling back. Fix the cause (the run log shows the failing service,
`AREA_ENV_FILE` or the VPS setup), then run the workflow again with
`gh workflow run deploy.yml -f version=main`.

An automatic run only deploys the head of main: rerunning an older commit's
CI does not replace a newer deployment. Going back is always explicit, in one
command, with a release tag or a commit of main whose CI published its images
(a release tag always has them):

```sh
gh release list
gh run list --workflow ci.yml --branch main --event push --status success   # commits with images
gh workflow run deploy.yml -f version=<vX.Y.Z or commit>
```

Each deployment uses the Compose files of the deployed commit, so only commits
that contain `compose.prod.yaml` can be deployed: `v0.1.0` and earlier cannot.

A migration is never rolled back: an older release runs against the newer
schema. Migrations must therefore stay backward compatible (add columns and
tables; drop them only once no deployed release reads them), or the database
must be restored.

## Prepare the VPS (once)

The only manual steps, done once per server.

1. **DNS.** The domain must resolve to the VPS. The OVH name
   `vps-15debcd3.vps.ovh.net` already does.
2. **Firewall.** Open TCP 22, 80 and 443 and UDP 443 (HTTP/3). Caddy needs
   port 80 reachable from the internet to obtain its certificate.

   ```sh
   sudo ufw allow OpenSSH && sudo ufw allow 80/tcp && sudo ufw allow 443
   sudo ufw enable
   ```

3. **Docker.** Install Docker Engine and the Compose plugin
   ([official instructions](https://docs.docker.com/engine/install/)).
4. **Deployment user.** CI connects as `deploy`, a user without password or
   sudo, allowed to run Docker. A key authenticates as the user whose
   `authorized_keys` lists its public half, wherever it was generated: here,
   `/home/deploy/.ssh/authorized_keys`.

   On the VPS, as your usual admin user:

   ```sh
   sudo adduser --disabled-password --gecos '' deploy
   sudo usermod -aG docker deploy
   sudo install -d -m 700 -o deploy -g deploy /home/deploy/.ssh
   ```

   On your machine, generate a key dedicated to CI, without passphrase (CI
   cannot type one):

   ```sh
   ssh-keygen -t ed25519 -N '' -C area-deploy -f ~/.ssh/area-deploy
   cat ~/.ssh/area-deploy.pub
   ```

   Back on the VPS, install that public key for `deploy`, replacing
   `ssh-ed25519 AAAA… area-deploy` with the line just printed:

   ```sh
   echo 'ssh-ed25519 AAAA… area-deploy' | sudo tee /home/deploy/.ssh/authorized_keys >/dev/null
   sudo chown deploy:deploy /home/deploy/.ssh/authorized_keys
   sudo chmod 600 /home/deploy/.ssh/authorized_keys
   ```

   From your machine, check that the key logs in as `deploy` and reaches
   Docker:

   ```sh
   ssh -i ~/.ssh/area-deploy -o IdentitiesOnly=yes deploy@vps-15debcd3.vps.ovh.net docker ps
   ```

   Once the private key is in the `AREA_DEPLOY_SSH_KEY` secret (below),
   delete it from your machine (`shred -u ~/.ssh/area-deploy`): it then only
   lives in GitHub. Membership of the `docker` group is equivalent to root on
   the VPS, so this key is used by CI only and never reused. If it leaks,
   remove its line from `authorized_keys` and generate another.

The checkout (`~/area`) and the images are created by the first deployment.
The VPS needs no GHCR login: both packages are public.

## Configure GitHub (once)

Settings, then Secrets and variables, then Actions:

| Name | Kind | Value |
| --- | --- | --- |
| `AREA_DEPLOY_HOST` | variable | `vps-15debcd3.vps.ovh.net`; deployment is skipped while it is unset |
| `AREA_DEPLOY_USER` | variable | `deploy` (the default) |
| `AREA_DEPLOY_KNOWN_HOSTS` | variable | the VPS host key, as a `known_hosts` line, verified as below |
| `AREA_DEPLOY_SSH_KEY` | secret | content of `~/.ssh/area-deploy` (the private key) |
| `AREA_ENV_FILE` | secret | the whole production `.env`, see below |
| `AREA_PUBLIC_API_URL` | variable | `https://vps-15debcd3.vps.ovh.net/api`, baked into the APK |

The host key tells CI it talks to the real VPS before it sends the
configuration. A scan crosses the network, so compare its fingerprint with the
one the VPS reports through a channel you already trust (the OVH console or
your existing SSH session), and upload that same verified file:

```sh
# On the VPS:
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
# On your machine: must print the same SHA256 fingerprint.
ssh-keyscan -t ed25519 vps-15debcd3.vps.ovh.net > vps.known_hosts
ssh-keygen -lf vps.known_hosts
```

Then:

```sh
gh variable set AREA_DEPLOY_HOST --body vps-15debcd3.vps.ovh.net
gh variable set AREA_DEPLOY_KNOWN_HOSTS < vps.known_hosts
gh secret set AREA_DEPLOY_SSH_KEY < ~/.ssh/area-deploy
gh secret set AREA_ENV_FILE < prod.env && shred -u prod.env
```

The known host line starts with the host name (`vps-15debcd3.vps.ovh.net
ssh-ed25519 AAAA…`); it is not the deployment key's public half.

### The production configuration

`AREA_ENV_FILE` holds every variable `compose.yaml` and `compose.prod.yaml`
need, written to `~/.config/area/.env` (mode 600) on every deployment: GitHub
is its single source, so a change is one `gh secret set` followed by a
deployment. Start from `.env.example`, never reuse the development values,
and keep a copy in the team's password manager: GitHub secrets cannot be read
back, and the PostgreSQL role passwords are only applied on the first start of
an empty volume.

- Database passwords (`POSTGRES_PASSWORD`, `AREA_MIGRATE_PASSWORD`,
  `AREA_APP_PASSWORD`): `openssl rand -hex 24`. Compose inserts them into
  connection URLs without escaping, so a base64 `/` or `+` breaks the
  migration.
- Keys (`AREA_CONFIRMATION_KEY`, `AREA_OAUTH_STATE_KEY`,
  `AREA_OAUTH_TOKEN_KEY`): `openssl rand -base64 32`, three different values;
  the token key must be exactly 32 bytes.
- **Never change `AREA_OAUTH_TOKEN_KEY` once users have connected services.**
  It encrypts the stored OAuth grants and key rotation is not implemented: a
  new key makes every existing grant unreadable, and users must connect their
  services again. Keep it identical in every `AREA_ENV_FILE` update.

For optional [Google sign-in](oidc.md), set the six `AREA_OIDC_*` variables
together. Use the public HTTPS callback under `/api/oidc/google/callback`.
Only the API receives these settings.

On top of the development variables, production needs:

| Variable | Example | Purpose |
| --- | --- | --- |
| `SITE_ADDRESS` | `vps-15debcd3.vps.ovh.net` | domain Caddy serves and gets a certificate for (`:80` in development) |
| `AREA_CONFIRMATION_KEY` | random base64 | signs confirmation mails; the public development fallback is refused |
| `AREA_OAUTH_RETURN_URL` | `https://<domain>/services` | page the OAuth flows return to |
| `AREA_GOOGLE_REDIRECT_URL` | `https://<domain>/api/oauth/gmail/callback` | also an authorized redirect URI of the Google OAuth client |
| `AREA_GITHUB_REDIRECT_URL` | `https://<domain>/api/oauth/github/callback` | also the callback URL of the GitHub OAuth App |
| `AREA_SMTP_ADDR`, `AREA_SMTP_FROM` | `smtp.example.org:587`, `area@example.org` | real relay; STARTTLS is required |
| `AREA_SMTP_USERNAME`, `AREA_SMTP_PASSWORD` | | relay credentials, if it needs them |

`AREA_IMAGE_TAG` is not part of it: the deployment sets it to the deployed
commit.

Without a relay yet, set `COMPOSE_PROFILES=local-mail`,
`AREA_SMTP_ADDR=mailpit:1025` and `AREA_SMTP_ALLOW_PLAINTEXT=true`: mails then
stay in Mailpit, reachable through an SSH tunnel to port 8025.

## Check or diagnose by hand

From anywhere, the same check the workflow runs, against the commit that
should be running: the version you deployed, or after a rollback the last
good commit (neither is necessarily the head of main):

```sh
expected=$(ssh <admin>@vps-15debcd3.vps.ovh.net sudo cat /home/deploy/.config/area/last-good)
scripts/deploy-check.sh https://vps-15debcd3.vps.ovh.net "${expected:?could not read the expected commit}"
```

On the VPS, as `deploy`:

```sh
cat ~/.config/area/deployed            # last commit started healthy
cat ~/.config/area/last-good           # last commit that passed the external check
cd ~/area && alias dc='docker compose --env-file ~/.config/area/.env -f compose.yaml -f compose.prod.yaml'
AREA_IMAGE_TAG=$(cat ~/.config/area/deployed) dc ps -a     # all healthy, migrate exited (0)
AREA_IMAGE_TAG=$(cat ~/.config/area/deployed) dc logs --since 10m api worker web
```

The first HTTPS start can take up to a minute while Caddy obtains the
certificate; `logs web` shows its ACME exchange if it fails (most often port 80
closed or DNS not pointing to the VPS).
