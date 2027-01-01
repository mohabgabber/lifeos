# Self-host LifeOS

Use a clean checkout of a reviewed release on a dedicated Linux Docker host. Core runs the API, downloads portal and PostgreSQL. A Windows or Android client creates the first household. The ten-minute Core setup time is a target. Building from source and downloading optional models can take longer.

## Before installation

* Install Python 3.10+ with tzdata, Git, Docker Engine and Compose v2 with `up --wait`. Use a local daemon. Docker access is privileged. Use a dedicated account, a private home folder and an encrypted data volume. Never expose Docker over the network.
* Start with at least 2 GiB RAM and 4 GiB free for Core or 8 GiB RAM and 12 GiB free with workers. Leave additional space for builds, media, backups and database copies. Size by measuring your own load. These are starting estimates.
* Point your DNS record at your reverse proxy. Configure HTTPS with a trusted certificate. Forward requests to the host's loopback port 8080, including WebSocket upgrades and HTTP ranges. Preserve the original Host header and allow streaming uploads. The certificate must already work from the server before setup. A minimal Caddy configuration on the host is shown below. Replace this reserved name everywhere.

```caddy
home.example.org {
    reverse_proxy 127.0.0.1:8080
}
```

## Install

From the project root run the following command. It checks dependencies, DNS, TLS, local port, RAM and disk, generates independent credentials and builds the selected commit. Repeating an interrupted setup preserves the keys.

```sh
python3 deployment/lifeos.py install --url https://home.example.org
```

To use a prebuilt server, add `--image ghcr.io/owner/lifeos@sha256:FULL_DIGEST --revision FULL_COMMIT_ID` with the exact values from an independently trusted release. Tags alone are rejected. A digest identifies a build but does not establish who built it. Use `doctor --url https://home.example.org` to run preliminary checks. Use `--port 8888` to change the local port and update the proxy target to match.

1. Run `python3 deployment/lifeos.py owner-key` in a private terminal. Never send the key to a shared log or issue.
2. Start a compatible LifeOS client and connect to your HTTPS address. Enter the setup key and create the owner and household. The owner key is no longer displayed after setup.
3. Sign in from the second device and connect the browser companion to the same server. Configure SMTP to send invitations. Populate the private `releases/` directory with verified native bundles to enable portal downloads and updates.

Source builds require a clean Git checkout at the intended commit. Run `git status --short` and review any changes. To deploy from a source archive without Git metadata, use the matching immutable image and full revision instead. Keep backups and runtime settings outside the checkout. Set Docker to a local Unix socket context and unset `DOCKER_HOST`. The operator commands never manage remote Docker contexts.

The default state path is `~/.local/state/lifeos`. Use `--state /private/path` before every subcommand to select a different location. The Compose project name derives from this path. Changing it creates a different installation. Keep state outside the checkout, private to the operator. Do not commit, email or upload state files. PostgreSQL uses a separate Docker volume. Keep your release checkout and container images for recovery.

## Full and individual workers

Add `--profile full` for a private Piper narration worker, Whisper base voice transcription and Cinema and Music encoders. Model downloads occur during builds. This requires network access to the distribution and language package repositories, GitHub and Hugging Face. Model licenses and CPU support must be reviewed for your environment. These workers have private internal networks, no database credentials and no published ports. Enable or disable individual workers with `--enable voice`, `--enable media`, `--enable transcription` and matching `--disable` flags. Use `update --profile core` to remove optional workers without replacing stored media.

Supply a mode 600 JSON file outside the checkout via `--options /private/options.json` for optional settings. Values must be strings. The file replaces the previous set of optional settings when supplied. Configuration is copied into private installation state. Omitted options remain unchanged on update.

* `LIFEOS_SOURCE_REPOSITORY` is optional for personal use. When sharing with others, set this public value to the HTTPS repository URL, for example `https://github.com/OWNER/lifeos`, without `/tree`, a revision or `.git`. The server appends `/tree/<full revision>` to point to the exact running source. Use a publicly readable repository and verify the link as a signed-out visitor. Never put credentials or a private host in this setting.
* Set `SMTP_ADDR`, `SMTP_FROM`, `SMTP_USER` and `SMTP_PASSWORD` for email. Configure `TRUSTED_PROXY_CIDRS` only for proxy addresses under your control.
* Leave `LIFEOS_OFFICIAL_ORIGIN` empty unless administering the original signed Android application's verified HTTPS site. Custom Android passkey deployments use `LIFEOS_ANDROID_PASSKEY_ORIGIN` and their own app association. Keep password access available until verified.
* External AI remains off unless you provide `LIFEOS_CF_ACCOUNT`, `LIFEOS_CF_TOKEN` and `LIFEOS_CF_FREE_ONLY` set to `"1"`. Review what the configured provider receives before use.
* VPN routing is never enabled implicitly. To attach an existing isolated Shield gateway, set `LIFEOS_SHIELD_ENDPOINT` and `LIFEOS_SHIELD_PUBLIC_KEY`, provision the local control and report directories, then use `--enable gateway`. Gateway keys, DNS and firewall settings are managed separately.

## Operation and migration

Run all commands from the checkout as the installation account. `status` prints a local diagnostic preview restricted to service names, health and resource usage. It does not transmit a report or show configuration. Low storage requires operator attention.

```sh
python3 deployment/lifeos.py status
python3 deployment/lifeos.py backup /encrypted/backup-001
python3 deployment/lifeos.py verify /encrypted/backup-001
```

Every backup destination must be new. The protected directory contains a PostgreSQL custom dump with database-backed uploads, the server configuration including private keys, and SHA-256 checksums. These files **are not encrypted by the CLI**. Store them in operator-controlled encrypted storage. Checksums detect damage, not malicious changes. Only import trusted backups. Separately preserve signed native releases, third-party media libraries, staged transfers, proxy configuration and gateway state.

When rehearsing on a second local port, add `--port 19082` to the restore command. Point the second HTTPS proxy at this port. Restore reads the original backup without changing it. Repeat the same options to resume a staged restore.

To migrate or test recovery, prepare a fresh host with the same release checkout, private state path and working TLS. Freeze writes on the old installation before the final backup. Transfer the backup securely. On the destination run:

```sh
python3 deployment/lifeos.py restore /encrypted/backup-001 --url https://replacement.example.org
```

The restore command requires an unused installation and creates a new database. If interrupted, retry with the identical backup and options. Once the import has completed, the controller reuses its staging database rather than creating a second writable copy. Never restore over the running household. An image-based backup requires the original image digest. An alternate image must match the original revision. Recheck provider settings, credentials and DNS, sign in, examine representative records and media, then reconnect clients. Keep only one writable copy.

## Updates

Check out a clean, reviewed commit and run `python3 deployment/lifeos.py update`, or provide the immutable `--image` and `--revision` pair. Schedule downtime. Pause incoming writes at the proxy until success. The tool prepares the image, stops the app, saves a private recovery snapshot, restores into a new database, runs the image's migrations and verifies service health and revision. A failed switch attempts to reactivate the previous application and database. If interrupted, inspect the state and run `recover` to resume the previous release. If your previous image is unavailable, restore it by digest first.

A manual `rollback --confirm` returns to the older database, hiding later edits. Take a backup first and reconcile changes before reverting. Previous databases and recovery snapshots are retained intentionally. Monitor disk space and create an explicit retention policy. Never prune the current or previous database. Database copies can make large updates take substantially longer. Retain the prior release checkout for worker or Compose changes. The CLI rolls back the app and database, not external service configuration.

The [release guide](RELEASES.md) covers signing, verification, client handoff and upgrades. Managed Stable downloads follow the active server revision. Beta downloads use a separate pointer. Existing manually staged releases and the beta subdirectory remain available when no managed version is installed. Returning to Stable waits for a newer stable build.

## Optional GitHub deployment

Public checks have read-only permissions and no deployment credentials. Image publishing and deployment are disabled unless explicitly configured by the repository owner. Use a hosted runner and review all workflow and deployment changes. Do not give untrusted checks access to your own runner.

1. Protect main and version tags. Require review of workflow and playbook edits. Create a GitHub environment named `production` restricted to main with required review and administrator bypass disabled. Protect release signing in its own environment.
2. Follow the [signing and publication checklist](RELEASES.md) before enabling `LIFEOS_PUBLISH_ENABLED=true`. The manual server workflow requires a protected version tag on main. It coordinates server, Windows, Android and browser releases. Verify that the host can pull the published container.
3. For private deployment, install the trusted management checkout in `/opt/lifeos` on the host and bootstrap Core as the dedicated deployment account using the default state directory. Update that management checkout separately when changing the deployment tooling. This playbook targets installations managed by this CLI. Migrate and rehearse any older private deployment before cutover.
4. Set the individual production secrets `DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_SSH_KEY` and `DEPLOY_HOST_KEY`. The host key must be a separately verified public Ed25519 key in `ssh-ed25519 BASE64` format without hostname or comment. Use a dedicated OpenSSH private key for the deployment account. This account requires Docker access and Ansible command execution. Restrict access to the dedicated deployment host. Runtime credentials remain on that host.
5. Enable `LIFEOS_PRODUCTION_ENABLED=true` only after the protections are in place. Review the exact commit and image digest before approval. The playbook calls the installed CLI over host-key-pinned SSH. Temporary inventory and key files are removed automatically. Inspect failures privately on the host. Never run two production pipelines concurrently.

Local checks: `python3 -B deployment/test_lifeos.py` and `ansible-playbook --syntax-check -i deployment/inventory.example.yml deployment/deploy.yml`. The CI drill creates a disposable isolated Compose project and verifies migration, restore and rollback after an intentional revision mismatch. To run it locally, use `python3 -B deployment/rehearse.py --local` on a test host with a local Docker context. This builds from the current working tree with a synthetic revision, downloads required base images and packages, uses an isolated network and random loopback port, and removes the temporary project, volume and image tags. It does not exercise a real domain or TLS setup.

---

Copyright © 2027 Mohab Gabber · [mohab.gabber@aktyvus.org](mailto:mohab.gabber@aktyvus.org)
