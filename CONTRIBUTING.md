# Contributing to LifeOS

Review the [LifeOS license](LICENSE) and [third-party notices](THIRD_PARTY.md) before offering code or assets. Contribute original changes under the same license. Identify any separate third-party material and its license. Use atomic commits with Conventional Commit messages. Git records the files, dates and authors. Describe the change in each commit and credit co-authors.

## Reproduce an issue

Start with the [operator guide](deployment/README.md) or [client setup](app/README.md). Reproduce against a disposable household with synthetic entries. Include the version, platform, steps, expected result and observed result. Use the [security process](SECURITY.md) for anything sensitive.

## Repository layout

Run commands from the repository root unless a step changes directories. The [Go module](go.mod) covers the [API feature map](backend/README.md), [shared packages](backend/internal/) and [commands](backend/cmd/). Build the server with `go build -o lifeos ./backend/cmd/lifeos`. Run it from the repository root so the process can find the [portal](web/) and [Atlas data](backend/internal/atlas/). The [Windows and Android clients](app/) share one Flutter project.

## Project icons

The vector source lives in `app/tool/app-icons.mjs`. Use Node with `@resvg/resvg-js` 2.6.2. Set `ONLY_ICON=projects` and run `node app/tool/app-icons.mjs sizes.png` to update the Projects tile and inspect the preview. Leave the preview file out of source control.

## Prepare a change

1. Work on `dev`. Short-lived `feature/*` and `agent/*` branches start from `dev`, merge only into `dev` and are deleted on merge. Keep related source, tests and user-facing documentation together.
2. Add a regression case. For UI changes, check narrow and wide windows, keyboard navigation, enlarged text and reduced motion. For changes to sync or storage, exercise two accounts and an interrupted connection.
3. Use GitHub Actions for the checks below and report any skipped prerequisites. Run database tests only against a disposable PostgreSQL database.
4. Describe every change, data migration, compatibility consequence and rollback step. Include upstream attribution, version, license and redistribution evidence for new dependencies or content.

```sh
go vet ./...
go test ./...
python3 -B deployment/test_lifeos.py
node deployment/ci/browser-contract.cjs
cd app
flutter pub get
flutter analyze
flutter test
```

Use the Go version in `go.mod` and the [Flutter toolchain](app/README.md). Keep production credentials, personal records and unredacted screenshots out of changes. Public tests must run without signing or deployment access. Follow the [Code of Conduct](CODE_OF_CONDUCT.md).

---

Copyright © 2027 Mohab Gabber · [mohab.gabber@aktyvus.org](mailto:mohab.gabber@aktyvus.org)
