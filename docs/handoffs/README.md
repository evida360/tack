# Handoff files

One file per story: `docs/handoffs/<STORY-ID>.md`. The story's builder creates it from `_TEMPLATE.md` (BLUEPRINT §18.3 and Appendix B.10).

- **Who writes and reads it:** the builder writes it; nobody else edits it. The coordinator reads it to merge the story, and copies its evidence lines into `docs/PROGRESS.md`.
- **Owned paths:** the "Owned paths" list must match the story in BLUEPRINT §17 exactly, because the CI checker (`go run ./internal/tools/ownedpaths`) reads it.
- **PR body:** the body of the story's pull request is the content of this file.
- **Record:** files stay after the merge as the record of what each story did and why.
