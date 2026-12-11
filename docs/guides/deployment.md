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

## Prepare the VPS (once)

These steps are manual and done once per server.

1. **DNS.** The domain must resolve to the VPS. The OVH name
   `vps-15debcd3.vps.ovh.net` already does.
2. **Firewall.** Open TCP 22, 80 and 443 and UDP 443 (HTTP/3). Caddy needs
   port 80 reachable from the internet to obtain its certificate.

   ```sh
   sudo ufw allow OpenSSH && sudo ufw allow 80/tcp && sudo ufw allow 443
   sudo ufw enable
   ```

3. **Docker.** Install Docker Engine and the Compose plugin
   ([official instructions](https://docs.docker.com/engine/install/)), then
   run it as a non-root deployment user:

   ```sh
   sudo adduser --disabled-password deploy
   sudo usermod -aG docker deploy
   ```

4. **Checkout.** Compose needs `compose.yaml`, `compose.prod.yaml` and
   `deploy/postgres/init/`:

   ```sh
   sudo -iu deploy git clone https://github.com/eliottraguin/Area.git area
   ```

5. **Configuration.** Create `~/area/.env` from `.env.example` with
   `chmod 600`. Generate every password and key (`openssl rand -base64 32`),
   never reuse the development values, and keep a copy in the team's password
   manager: the PostgreSQL role passwords are only applied on the first start
   of an empty volume. On top of the variables of `compose.yaml`, production
   needs:

   | Variable | Example | Purpose |
   | --- | --- | --- |
   | `AREA_IMAGE_TAG` | `v0.1.0` or a full commit SHA | images to run |
   | `AREA_SITE_ADDRESS` | `vps-15debcd3.vps.ovh.net` | domain Caddy serves and gets a certificate for |
   | `AREA_CONFIRMATION_KEY` | random base64 | signs confirmation mails; the public development fallback is refused |
   | `AREA_SMTP_ADDR`, `AREA_SMTP_FROM` | `smtp.example.org:587`, `area@example.org` | real relay; STARTTLS is required |
   | `AREA_SMTP_USERNAME`, `AREA_SMTP_PASSWORD` | | relay credentials, if it needs them |

   Without a relay yet, add `--profile local-mail` to every command and set
   `AREA_SMTP_ADDR=mailpit:1025` and `AREA_SMTP_ALLOW_PLAINTEXT=true`: mails
   then stay in Mailpit, reachable through an SSH tunnel to port 8025.

6. **GHCR access.** The `area-server` and `area-web` packages are public:
   no login is needed to pull them.

## Deploy a version

```sh
cd ~/area && git pull --ff-only
export AREA_IMAGE_TAG=v0.1.0   # or set it in .env
docker compose -f compose.yaml -f compose.prod.yaml pull
docker compose -f compose.yaml -f compose.prod.yaml up -d --no-build --wait --wait-timeout 180
```

`--wait` fails when a service does not become healthy or when `migrate`
fails; api and worker never start on a schema that failed to migrate.

Redeploying an earlier version is the same command with an earlier tag. A
migration is not rolled back: an older release must be compatible with the
newer schema, or the database must be restored.

## Check a deployment

From outside the server, the same point of view as a user:

```sh
scripts/deploy-check.sh https://vps-15debcd3.vps.ovh.net <expected commit SHA>
```

It exits non-zero on the first failure, which a pipeline can use to roll back:

1. the web client is served over HTTPS with a valid certificate;
2. `/api/version` reports the expected commit (`git rev-parse v0.1.0^{commit}`
   for a tag);
3. `/api/health` answers 200 within one second, and lists the failing
   dependencies otherwise;
4. `/api/services` returns a non-empty catalogue.

On the server, to diagnose:

```sh
docker compose -f compose.yaml -f compose.prod.yaml ps -a   # all healthy, migrate exited (0)
docker compose -f compose.yaml -f compose.prod.yaml logs --since 10m api worker web
```

The first HTTPS start can take up to a minute while Caddy obtains the
certificate; `logs web` shows its ACME exchange if it fails (most often port 80
closed or DNS not pointing to the VPS).
