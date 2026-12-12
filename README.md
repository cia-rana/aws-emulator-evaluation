# aws-emulator-evaluation

**https://cia-rana.github.io/aws-emulator-evaluation/**

Shows how much of each AWS service
[aws/aws-emulator](https://github.com/aws/aws-emulator) supports, release by
release, and what changed between any two releases. Unofficial.

The data comes from the `scores.json.gz` file attached to each emulator release.
A workflow checks for new releases every 30 minutes and updates the site.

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
