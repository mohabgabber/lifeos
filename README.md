<p align="center">
  <img src="web/lifeos.svg" width="88" alt="LifeOS">
</p>

<h1 align="center">LifeOS</h1>

<p align="center">Copyright © 2027 <strong>Mohab Gabber</strong> · <a href="mailto:mohab.gabber@aktyvus.org">mohab.gabber@aktyvus.org</a></p>

<p align="center">A self-hosted workspace for your day, your health, your projects and your household.</p>

<p align="center">
  <a href="deployment/README.md"><img src="docs/badges/server.svg" alt="Self-host the server"></a>
  <a href="app/README.md#windows"><img src="docs/badges/windows.svg" alt="Windows installation"></a>
  <a href="app/README.md#android"><img src="docs/badges/android.svg" alt="Android installation"></a>
  <a href="app/README.md#browser-companion"><img src="docs/badges/chrome.svg" alt="Browser companion installation"></a>
</p>

**2.8.0 local preview.** Public releases and binary downloads are pending verification. The original LifeOS code is source-available under the [LifeOS Noncommercial Public Source License 1.0](LICENSE). Commercial use is prohibited. If you distribute or host LifeOS for others, keep the exact source public indefinitely, preserve the license and notices, and publish a dated record of changes. See the [distribution guide](docs/distribution.md) and [third-party review](THIRD_PARTY.md).

[Documentation](docs/README.md) · [Self-hosting](deployment/README.md) · [Privacy](docs/privacy.md) · [Roadmap](ROADMAP.md) · [Changes](CHANGELOG.md)

## Take a tour

[See the Windows and Android walkthrough](docs/tour.md) · [Upgrade from 2.7.1](docs/upgrade.md) · [Prepare a signed release](deployment/RELEASES.md)

| Try this | What to look for |
| --- | --- |
| Plan a morning | Create a project task, place it on the Daily timeline and start a work timer. |
| Review a day | Compare activity in Health and Daily, then capture a reflection in Journal. |
| Share selectively | Add a household expense in Finance and inspect its visibility from another member's account. |
| Test a second device | Sign in to the same server on Android and Windows, then check a change on both. |

Use fictional entries while evaluating the preview. Keep a separate test household for demos and screenshots.

## Run a household

A Linux host runs the Go API and PostgreSQL. The Windows and Android applications connect to the HTTPS address you choose. The optional browser companion pairs with that same household. The browser portal handles sign-in and client downloads.

1. Start from a clean checkout. Prepare Docker, Compose, Python 3.10+, Git, DNS and an HTTPS reverse proxy using the [host prerequisites](deployment/README.md#before-installation).
2. Replace the example origin with your own. From the checkout root, run the following command.

```sh
python3 deployment/lifeos.py install --url https://home.example.org
```

3. Run `python3 deployment/lifeos.py owner-key` privately on that machine. [Build or install a native client](app/README.md), enter the HTTPS address and use the key to create your household.
4. Run `python3 deployment/lifeos.py status` to check the services. Practice a [backup and recovery](deployment/README.md#operation-and-migration) before storing real data.

Core includes the API, portal and database. Add `--profile full` to install optional local narration, transcription and media workers. These builds download additional software and model files. Review resource use, external providers and retention in the [operator guide](deployment/README.md).

## Compatibility targets

These are build and evaluation targets. Device certification and clean-host testing are pending.

| Component | Target | Requirements |
| --- | --- | --- |
| Server | Linux x86-64 | Docker Engine, Compose v2 with `--wait`, PostgreSQL 17, HTTPS |
| Core resources | Small server | Start with 2 GiB RAM and 4 GiB free plus build, media and backup space |
| Full resources | Worker-enabled server | Start with 8 GiB RAM and 12 GiB free plus data and model storage |
| Windows | Windows 10/11 x64 | Native Flutter desktop client |
| Android | Android 11 or later | API 30+, signed APK for upgrades |
| Browser | Chrome desktop with Manifest V3 | Permission for your server and explicit account pairing |
| Protocol | Matching server and clients | Test API v1 compatibility before mixing versions |

Use the same reviewed revision across platforms when evaluating this preview. Keep Stable as the default. Beta is an opt-in for a specific device and server. See [update and rollback instructions](deployment/README.md#updates).

## Find the code

| Area | Location |
| --- | --- |
| Go API and database | [Backend feature map](backend/README.md) · [SQL](backend/sql/) · [API reference](docs/API.md) |
| Windows and Android | [Flutter app](app/) |
| Browser | [Sign-in and downloads](web/) · [Daily extension](extension/daily/) |
| Hosting | [Deployment](deployment/) · [Optional workers](workers/) |

## Help improve LifeOS

Read the [contributor guide](CONTRIBUTING.md) and [community expectations](CODE_OF_CONDUCT.md). Use a minimal synthetic reproduction for bug reports. Report sensitive issues through the [security process](SECURITY.md). Keep personal information, production configuration and private diagnostics out of public discussions.

---

See the [copyright notice](NOTICE) for ownership and contact details.
