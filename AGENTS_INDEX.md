# File index

Generated from first-line comments by `scripts/update_agents_file_index.py`. Do not edit below the heading.

- `.custom-gcl.yml`: Build the golangci-lint binary with the shared project linters.
- `.github/workflows/ci.yml`: Run Ubuntu checks, coverage and separate CodeQL analysis.
- `.github/workflows/release-start.yml`: Publish the Go module through the shared maruel/release workflow after push CI.
- `.golangci.yml`: Static analysis and formatting rules for the Go code.
- `AGENTS.md`: Working in httpjson
- `Makefile`: Format, verify and test Go sources and the agent index.
- `README.md`: httpjson
- `RELEASE_NOTES.md`: Pending httpjson release notes
- `example_test.go`: Demonstrate HTTP JSON requests.
- `httpjson.go`: JSON REST client: Get/Post, response decoding, unknown-field detection, lenient decoding
- `httpjson_test.go`: Test HTTP JSON request encoding and response handling.
- `pyproject.toml`: Locked Python development tools and repository script checks.
- `scripts/check-staged.sh`: Checks that the staged snapshot has a current file index.
- `scripts/install-git-hooks.sh`: Configures this checkout to run the repository's versioned Git hooks.
- `scripts/lint_binaries.py`: Lint git-tracked files for unexpected binary data and executable files.
- `scripts/update_agents_file_index.py`: AGENTS_INDEX.md generation, first-line topic validation
