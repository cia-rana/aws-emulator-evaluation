# aws-emulator-evaluation

A GitHub Pages site that shows how much of each AWS service
[aws/aws-emulator](https://github.com/aws/aws-emulator) supports, built from the
`scores.json.gz` file attached to every release of the emulator. This is an
unofficial project.

- **Overview** (`index.html`): summary for a version and a table of all services
- **Service page** (`service.html?s=<service>`): every check of one service, with
  failure details and per-operation step counts
- **Compare** (`diff.html?from=<tag>&to=<tag>`): what changed between two versions

The pages are in English by default and can be switched to Japanese. They follow
the system light/dark setting, which can be overridden in the header.

## How it works

```
aws/aws-emulator releases ──▶   cmd/ingest    ──▶ site/data/ ──▶ GitHub Pages
        (scores.json.gz)        (GitHub Actions)     (also kept on the `data` branch)
```

`.github/workflows/update.yml` runs every 30 minutes. It restores the stored
data from the `data` branch, ingests any release it has not seen, and deploys
only when something changed. Releases of another repository cannot trigger a
workflow here, which is why it polls.

### Data format

A score file is about 24 MB unpacked and there are several releases a day, so
the raw files are not published. For each check, only the versions at which its
outcome changed are stored:

| File | Contents |
|---|---|
| `data/versions.json` | Ingested releases, oldest first, with totals and changes from the previous one |
| `data/summary.json` | Per service: `[versionIndex, passed, failed, skipped]` at every version where something changed |
| `data/services/<slug>.json` | Per service: its checks with `[versionIndex, outcome]` change points |
| `data/details/<slug>.json` | Per service: failure details for the latest version and per-operation step counts; loaded only when opened |

Outcomes are `p` (passed), `f` (failed), `s` (skipped) and `-` (not present in
that version). A check that involves several services is listed under each of
them; overall totals count it once.

### GitHub Pages limits

| Limit | How it is handled |
|---|---|
| Site and repository size (1 GB) | Change-point data; the `data` branch is a single force-pushed commit. The build warns at 500 MB and fails at 900 MB. Set the repository variable `MAX_VERSIONS` to keep only the newest N versions. |
| Builds per hour | Deployed through Actions; polling batches releases; no deployment without changes |
| Deployment timeout | Incremental ingest; a fixed number of files |
| Bandwidth (100 GB a month) | The overview loads two small files. Service files are fetched only when needed, are addressed by content hash, and are kept in the browser's Cache Storage, so an unchanged file is never downloaded twice. Failure details are a separate file that loads on demand. JSON is minified and GitHub Pages serves it gzip-compressed. Nothing is deployed when no release is new, so cached copies stay valid. |

## Running locally

Tools are managed with [mise](https://mise.jdx.dev/): `mise install` provides the
Go and GitHub CLI versions named in `mise.toml`. The Go code uses only the
standard library.

```bash
mise run test
```

```bash
mise run ingest -- -limit 5
```

```bash
mise run serve
```

`ingest` reads the public GitHub API; set `GH_TOKEN` to avoid the
unauthenticated rate limit. `-rebuild` discards the existing data, and
`-scores-dir DIR` reads `<tag>.json(.gz)` files from a directory instead.

### Workflow dependencies

Workflows name actions by tag, and `.github/workflows/actions.lock` pins every
direct and transitive action to a commit
([workflow lockfiles](https://docs.github.com/en/actions/concepts/security/workflow-dependency-lockfiles)).
After adding or changing a `uses:` line, regenerate it:

```bash
mise run lock
```

The **Verify lockfile** workflow fails when the two are out of sync.

## Setting up a fork

1. In **Settings → Pages**, set the source to **GitHub Actions**.
2. Run the **Update site** workflow once with **rebuild** enabled.

## Security notes

- The site is static, has no third-party scripts, and sets a strict
  Content-Security-Policy. Data from score files is only ever inserted as text.
- The workflows use the minimum permissions per job, a pinned runner image, and
  actions pinned to commits through the lockfile.
- Score files come from another repository: they are only fetched from GitHub
  over HTTPS, size-capped before and after decompression, and service names are
  reduced to `[a-z0-9-]` before they are used as file names.
