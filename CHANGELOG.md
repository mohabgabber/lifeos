# LifeOS changes

## 2.8.0 · Unreleased preview

Work in progress. Inclusion here does not establish platform verification or publication.

- Introduce Core and Full self-hosting options with installation checks, a private owner key, deployment diagnostics and database recovery tooling.
- Separate Stable and Beta updates by installation and server. Manual package exports continue to use Stable.
- Prepare reusable public build checks and an opt-in release pipeline with protected Ansible deployment.
- Route the floating timer to Daily and retire the standalone Mind, Markets, Forecasts and Research screens. Keep tools in the correct workspace and refresh the Projects icon.
- Revise Daily spacing, timeline and floating timer behavior, and expand Journal writing tools.
- Include the LifeOS Noncommercial Public Source License 1.0, the copyright notice and version-specific source links in shared builds.
- Show a server QR on the signed-in download page. On Android, confirm the destination before connecting.
- Recover interrupted recordings in a private local Journal draft, and attach a saved place name without reading the movement history.
- Apply a shared workspace layout and original artwork. Include local performance measurements for profile builds.
- Expand private exports and deletion, including protection for older device writes.
- Prepare joint client signing and deployment with separate approvals, versioned packages and rollback support.
- Change Go, Dart and Android resource namespaces. Retain installed Android component names for upgrade continuity.
- Organize the repository around the Go backend, Flutter app and web portal. Split the server into [feature packages](backend/README.md) with a single entry point in `backend/cmd/lifeos/`. Group SQL under the backend and feature guides under [documentation](docs/README.md).

See the [dated file index](docs/changes-2.8.0.md) for changes by component.

Before an upgrade, read the [operations guide](deployment/README.md#operation-and-migration). Check the exact release notes and known limitations for the installed build.

---

Copyright © 2027 Mohab Gabber · [mohab.gabber@aktyvus.org](mailto:mohab.gabber@aktyvus.org)
