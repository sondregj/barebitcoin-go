# Bare Bitcoin client for Go

Bare Bitcoin is a norwegian service for exchanging and holding Bitcoin.
It provides an open API that this package implements a client library for.
Additionally, there is a CLI implemented in `cmd/barebitcoin` that wraps all the API operations.

## Guidelines

- Keep diffs minimal and to the point
- Don't make unnecessary changes without consent
- The client should be idiomatic to Go
  - Use Go style initialisms even when the API uses camel case

## Commits

If the user asks you to commit automatically, do so at logical steps.
Never push unless explicitly asked to do so.

### Renames

Move and rename files with `git mv`, never by writing a new file and deleting the old one, so git detects the rename and history follows the file. Keep content changes small in the same commit, or make them in a separate one, so the rename stays detectable.

### Messages

Use the following format for subject lines:

```
<area>: <description>
```

Example: `docs: add new guide for agents`

The area should be one of the following:

- A directory relative to the repository root, naming the component rather than its internals (e.g. `docs`, `language/ast`, `cmd/dex` rather than `cmd/dex/commands`)
- A meta area (e.g. `docker`, `github`)

Area can be omitted for repo-wide changes.

General rules:

- Use the imperative mood, e.g. "add feature" instead of "added feature"
- Keep the subject line short (50 characters or less)
- Focus the subject line on what changed, not how or why
- Be concrete and plain, e.g. "accept testing.TB in NoError" instead of "generalize error assertion"
- For non-obvious changes, add a body explaining what changed and why (may reference issues or pull requests)
- Wrap the body at 72 characters
- Use lowercase for the subject line, except for identifiers, proper nouns and acronyms

### Attribution

When you create or amend a commit, end the message with an `Assisted-by` trailer identifying yourself, after a blank line:

```
Assisted-by: <Model Name> via <Tool Name>
```

Examples: `Assisted-by: Claude Opus 5.5 via Claude Code`, `Assisted-by: GPT 6.1 Sol via Zed Agent`

- The tool is the agent harness by its product name (e.g. `Claude Code`, `Zed Agent`, `Codex`)
- Take your model name from your system prompt or environment, not from memory, since models often misremember their own version. If it isn't stated there, ask the user.
- Write the vendor's display name with full version and variant (e.g. `Claude Opus 5.5`, `GPT 6.1 Sol`), not a model ID or slug (`claude-opus-5-5`, `GPT-6.1-Sol`)
- Never add `Co-authored-by`, `Signed-off-by` (reserved for the human committer), or "Generated with" lines for an AI
- Never remove or alter trailers added by humans or other agents
- When amending, keep a single `Assisted-by` trailer for yourself

## Updating the client

`openapi.yaml` is the source of truth for the Bare Bitcoin API. Before updating
`client.go`, refresh the spec:

```sh
make openapi
```

Then update `client.go` to match any new or changed endpoints, types, and
fields. Keep `cmd/barebitcoin/main.go` in sync with any breaking signature
changes.
