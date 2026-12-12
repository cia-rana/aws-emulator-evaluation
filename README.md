# aws-emulator-evaluation

**https://cia-rana.github.io/aws-emulator-evaluation/**

Shows how much of each AWS service
[aws/aws-emulator](https://github.com/aws/aws-emulator) supports, release by
release, and what changed between any two releases. Unofficial.

The data comes from the `scores.json.gz` file attached to each emulator release.
A workflow checks for new releases every 30 minutes and updates the site.

[![A tour of the site: the overview with the pass rate over time, the list of services, a service's page with its operations, the comparison of two versions, and the search.](docs/tour.gif)](https://cia-rana.github.io/aws-emulator-evaluation/)

## Development

Requires [mise](https://mise.jdx.dev/).

```bash
mise install
```

```bash
mise run test
```

```bash
mise run ingest -- -limit 5
```

```bash
mise run serve
```

After changing a `uses:` line in a workflow, update the lockfile:

```bash
mise run lock
```

## More

- [Accessibility](ACCESSIBILITY.md)
- [License](LICENSE) (MIT)
