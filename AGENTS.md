# VideoCutlist

## Private Beads workspace

Before tracked work, read `.beads/WORKFLOW.md` in the repository resolved by
`bd where`. If it cannot resolve the workspace, request onboarding first.
Git clones and source archives omit the private `.beads/` workspace.

Reserve `docs/` for client-facing Markdown. Keep development specifications in
`.beads/specs/<feature>/spec.md` and notes in `.beads/development/`.

## Domain docs

Domain documentation uses a single-context layout:

- Before exploring, read root `CONTEXT.md` (glossary and shared model) and relevant
  ADRs under `.beads/adr/` when present; proceed silently when absent.
- Create these documents lazily through domain modeling when terminology or
  decisions are resolved. Use glossary terms, avoid rejected synonyms, and
  reconsider or flag missing concepts for domain modeling.
- Explicitly identify output that contradicts an existing ADR.
