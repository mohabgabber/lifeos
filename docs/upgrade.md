# Upgrade from 2.7.1

Keep your existing database, state directory, app signing identities and verified domain. Save a backup and rehearse its restore on a separate machine before changing the active deployment. Stop during rehearsal if an old resource cannot be positively identified.

## Names with installed state

The application is LifeOS. The Go and Dart modules use `lifeos`. The Android resource namespace is `co.gabber.lifeos`. Previously registered Android service, activity, provider, shortcut, widget, job and receiver names remain fully qualified in the manifest. Keep the historical application ID, its signing certificate, notification channels, content authority and verified App Links. Changing any of these on an existing device can disconnect its saved state. New deployments with their own app identity must regenerate their manifest and association files before signing.

On Windows keep the installer ID, executable, protocol registrations and update verification key. Upgrade over the prior installation and verify the installed build number before cleaning up. Preserve persisted storage keys, older app record identifiers, app data volumes, database roles, key material and saved server origins.

## Existing operators

For the older development Compose file, set `COMPOSE_PROJECT_NAME` to the exact previous project name from `docker compose ls` before using the renamed checkout. Inspect the mounted volumes before starting. The new Core installer uses its own project and state directory. Never point an empty installation at an existing household name. Keep legacy paths in the old installation until migration is complete. The optional helper examples now refer to `/etc/lifeos` and `/opt/lifeos`. Transfer existing configuration and file ownership privately, without committing it.

Use the [operator backup, migration and recovery procedure](../deployment/README.md#operation-and-migration) on CLI-managed deployments. Older installations need a private operator migration of the database, media, deployment configuration and security keys. Only enable a new deployment after comparing record counts, sign-in, app PINs, saved downloads, sync and rollback. Keep the old system offline during the final switch. Never run both deployment jobs against production.

## Acceptance

Upgrade a Windows and an Android client on a fixture household. Check PINs, sign-in, profile, downloads, notifications, widgets, Journal drafts and LifeOS update eligibility. Pair an independent second installation with the same login name and verify the two sets of media, notifications and pending edits never mix. Sign back in to the first installation. Check expiration, deletion while offline and recovery on both clients. Record tested versions and results before publishing.
