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
4. if step 2 or 3 fails, the previously deployed commit is redeployed and
   checked, and the run fails, so the failure is visible on main.

Redeploy any earlier release or commit of main, in one command:

```sh
gh workflow run deploy.yml -f version=v0.1.0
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
| `AREA_DEPLOY_KNOWN_HOSTS` | variable | output of `ssh-keyscan -t ed25519 vps-15debcd3.vps.ovh.net`, checked against the VPS's own key |
| `AREA_DEPLOY_SSH_KEY` | secret | content of `~/.ssh/area-deploy` (the private key) |
| `AREA_ENV_FILE` | secret | the whole production `.env`, see below |
| `AREA_PUBLIC_API_URL` | variable | `https://vps-15debcd3.vps.ovh.net/api`, baked into the APK |

```sh
gh variable set AREA_DEPLOY_HOST --body vps-15debcd3.vps.ovh.net
ssh-keyscan -t ed25519 vps-15debcd3.vps.ovh.net | gh variable set AREA_DEPLOY_KNOWN_HOSTS
gh secret set AREA_DEPLOY_SSH_KEY < ~/.ssh/area-deploy
gh secret set AREA_ENV_FILE < prod.env && shred -u prod.env
```

### The production configuration

`AREA_ENV_FILE` holds every variable `compose.yaml` and `compose.prod.yaml`
need, written to `~/.config/area/.env` (mode 600) on every deployment: GitHub
is its single source, so a change is one `gh secret set` followed by a
deployment. Start from `.env.example`. Generate every password and key with
`openssl rand -base64 32`, never reuse the development values, and keep a copy
in the team's password manager: GitHub secrets cannot be read back, and the
PostgreSQL role passwords are only applied on the first start of an empty
volume.

On top of the development variables, production needs:

| Variable | Example | Purpose |
| --- | --- | --- |
| `SITE_ADDRESS` | `vps-15debcd3.vps.ovh.net` | domain Caddy serves and gets a certificate for (`:80` in development) |
| `AREA_CONFIRMATION_KEY` | random base64 | signs confirmation mails; the public development fallback is refused |
| `AREA_SMTP_ADDR`, `AREA_SMTP_FROM` | `smtp.example.org:587`, `area@example.org` | real relay; STARTTLS is required |
| `AREA_SMTP_USERNAME`, `AREA_SMTP_PASSWORD` | | relay credentials, if it needs them |

`AREA_IMAGE_TAG` is not part of it: the deployment sets it to the deployed
commit.

Without a relay yet, set `COMPOSE_PROFILES=local-mail`,
`AREA_SMTP_ADDR=mailpit:1025` and `AREA_SMTP_ALLOW_PLAINTEXT=true`: mails then
stay in Mailpit, reachable through an SSH tunnel to port 8025.

## Check or diagnose by hand

From anywhere, the same check the workflow runs:

```sh
scripts/deploy-check.sh https://vps-15debcd3.vps.ovh.net "$(git rev-parse origin/main)"
```

On the VPS, as `deploy`:

```sh
cat ~/.config/area/deployed            # commit running now
cd ~/area && alias dc='docker compose --env-file ~/.config/area/.env -f compose.yaml -f compose.prod.yaml'
AREA_IMAGE_TAG=$(cat ~/.config/area/deployed) dc ps -a     # all healthy, migrate exited (0)
AREA_IMAGE_TAG=$(cat ~/.config/area/deployed) dc logs --since 10m api worker web
```

The first HTTPS start can take up to a minute while Caddy obtains the
certificate; `logs web` shows its ACME exchange if it fails (most often port 80
closed or DNS not pointing to the VPS).
