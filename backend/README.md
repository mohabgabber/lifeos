# LifeOS backend

The [LifeOS command](cmd/lifeos/) starts one API server. Features live in separate Go packages and share a PostgreSQL database. Run the commands below from the repository root. The [Go module](../go.mod) also covers shared assets outside the backend.

## Where to start

| Working on | Packages |
| --- | --- |
| Sign-in, household access and preferences | [Identity](identity/) · [Household](household/) · [Profile](profile/) |
| Briefings, planning and routines | [Home](home/) · [Daily](daily/) · [Projects](projects/) · [Weather](weather/) |
| Private entries and activity | [Journal](journal/) · [Health](health/) · [Activity](activity/) |
| Money and simulations | [Finance](finance/) · [Markets](markets/) · [Work Lab](worklab/) · [Work Lab data](careers_data/) |
| Courses, exercises and data formats | [Academy](academy/) · [Research](research/) · [Packages](packages/) · [Schemas and examples](contracts/) |
| Playback and speech | [Music](music/) · [Cinema](cinema/) · [Shared media](media/) · [Narration](narration/) |
| Games and utilities | [Games](games/) · [Campaigns](campaigns/) · [Atlas](atlas/) · [Toolbox](toolbox/) · [Shield](shield/) |
| Device data and operations | [Storage](storage/) · [Sync](syncdata/) · [Updates](updates/) · [Server status](serverinfo/) · [System](system/) |

For example, a change to a voice entry starts in [Journal](journal/). An accounting journal entry belongs to [Finance](finance/service/). For a route shared by multiple features, check the [platform helpers](internal/platform/), [routing](routing/) and [HTTP API](https://github.com/mohabgabber/lifeos/wiki/API). Database definitions live in [SQL](sql/).

## Build and check

```sh
go build -o lifeos ./backend/cmd/lifeos
go test ./backend/daily/...
go vet ./...
go test ./...
```

Use the Go toolchain specified in [go.mod](../go.mod). Set `LEDGER_TEST_DATABASE_URL` to a disposable PostgreSQL database for [integration checks](integration/). Without that setting some database tests are skipped. Keep the [portal](../web/) and [Atlas assets](internal/atlas/) available relative to the server working directory.

See [self-hosting](../deployment/README.md) for configuration and [contributing](../CONTRIBUTING.md) for the remaining checks.
