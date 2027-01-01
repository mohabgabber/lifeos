# Contributing to LifeOS

LifeOS 2.8.0 is a local preview. Review the [LifeOS license](LICENSE) and [third-party notices](THIRD_PARTY.md) before offering code or assets. Contribute original changes under the same license. Identify any separate third-party material and its license. List the files, changes, date and authors in the change record.

## Reproduce an issue

Start with the [operator guide](deployment/README.md) or [client setup](mobile/README.md). Reproduce against a disposable household with synthetic entries. Include the version, platform, steps, expected result and observed result. Use the [security process](SECURITY.md) for anything sensitive.

## Project icons

The vector source lives in `tools/app-icons.mjs`. Use Node with `@resvg/resvg-js` 2.6.2. Set `ONLY_ICON=projects` and run `node tools/app-icons.mjs sizes.png` to update the Projects tile and inspect the preview. Leave the preview file out of source control.

## Prepare a change

1. Branch from the active development branch. Keep related source, tests and user-facing documentation together.
2. Add a regression case. For UI changes, check narrow and wide windows, keyboard navigation, enlarged text and reduced motion. For changes to sync or storage, exercise two accounts and an interrupted connection.
3. Run the relevant checks below and report any skipped prerequisites. Run database tests only against a disposable PostgreSQL database.
4. Describe every change, data migration, compatibility consequence and rollback step. Add a dated entry to [the changelog](CHANGELOG.md). Include upstream attribution, version, license and redistribution evidence for new dependencies or content.

```sh
go vet ./...
go test ./...
python3 -B deployment/test_lifeos.py
node ci/browser-contract.cjs
cd mobile
flutter pub get
flutter analyze
flutter test
```

Use the Go version in `go.mod` and the [Flutter toolchain](mobile/README.md). Keep production credentials, personal records and unredacted screenshots out of changes. Public tests must run without signing or deployment access. Follow the [Code of Conduct](CODE_OF_CONDUCT.md).

---

Copyright © 2027 Mohab Gabber · [mohab.gabber@aktyvus.org](mailto:mohab.gabber@aktyvus.org)
