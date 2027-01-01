# Agent instructions

These instructions are for AI coding agents assisting a human contributor to Stash. The human is the author of the contribution and is responsible for it.

## The human's responsibilities

Stash has an [AI Usage Policy](docs/AI_POLICY.md). To keep the contributor within it:

- Leave issues, pull requests, their descriptions and all comments for the human to write and submit. Offer facts they can use, such as what changed and which checks ran.
- When you finish, remind the human to disclose AI usage in the pull request, test the change manually, and make sure they can explain every line of it.
- Before starting a large feature, ask whether it has been discussed with the maintainers. Large LLM-generated features from outside contributors are not being accepted.

## Before writing code

- Read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) when a change crosses layers (GraphQL, resolver, service, database, UI) or you don't know where code belongs. It has the steps for adding a GraphQL field and a database migration.
- Read [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) to set up, build or run Stash. On Windows, `make` is usually `mingw32-make`.
- Find the closest existing feature and follow its pattern. Scenes, performers, tags and the other entities mirror each other, so most changes have a precedent. Search for an existing helper or component before adding one.

## Scope

- Make the smallest change that resolves one issue. Report unrelated problems to the human and leave that code as it is.
- Ask before adding a dependency, a setting or a new abstraction. Stash's core is deliberately minimal, and some features belong in a plugin. See the design vision in [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md).

## Rules

- **Layers:** SQL lives in `pkg/sqlite`, behind the interfaces in `pkg/models`. Resolvers in `internal/api` reach data through those interfaces.
- **Migrations:** Every schema change is a new migration with a matching `appSchemaVersion` bump. Existing migrations have already run on users' databases, so treat them as frozen.
- **UI text:** Add user-facing strings to `ui/v2.5/src/locales/en-GB.json`, with message IDs in alphabetical order. Translations for other languages come from Weblate.
- **Plugin API:** Names passed to `PatchComponent`, `PatchContainerComponent` and `PatchFunction`, and everything on `PluginApi`, are public. Renaming or removing one breaks users' plugins, so ask first. Record changes in `ui/v2.5/src/docs/en/Manual/UIPluginApi.md`.
- **User-facing behaviour:** Update the matching page in `ui/v2.5/src/docs/en/Manual/`.

## Generated code

Change the source, then regenerate the output:

| Source | Command | Output |
|---|---|---|
| `graphql/schema/`, `gqlgen.yml` | `make generate` | `internal/api/generated_*.go`, `ui/v2.5/src/core/generated-graphql.ts` (both untracked) |
| `ui/v2.5/graphql/` | `make generate-ui` | `ui/v2.5/src/core/generated-graphql.ts` (untracked) |
| `ReaderWriter` interfaces in `pkg/models/` | `make generate-test-mocks` | `pkg/models/mocks/` |
| `go:generate` directives in `internal/api/loaders/` | `make generate-dataloaders` | `internal/api/loaders/*_gen.go` |
| `graphql/stash-box/`, `.gqlgenc.yml` | `make generate-stash-box-client` | `pkg/stashbox/graphql/` |

## Verification

A change is done when every check for the code it touches passes:

- **Go:** `make fmt`, `make lint` and `make it`. `make test` skips the integration tests, which include most of the `pkg/sqlite` tests.
- **UI:** `make fmt-ui` and `make validate-ui`.
- **GraphQL schema:** `make generate`, then both sets above.

Cover backend changes with tests. The UI has no automated tests, so give the human specific steps to test UI changes in the browser.

In your final report, list the checks you ran and their results, and name any you could not run. Describe something as tested only if you ran it.
