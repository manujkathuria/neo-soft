# Development workflow

## Plan

- Create a GitHub issue before meaningful development work. Describe the problem, scope, and observable acceptance criteria. Keep corrections to existing work under the same issue.
- Add development issues to the GitHub Project. Track them through Backlog, Ready, In progress, In review, and Done.
- Move work to Ready when its scope and acceptance criteria are agreed. Discuss one decision at a time before implementing it.

## Implement and review

1. Inspect local changes and the base branch. Create a descriptive task branch from updated main, preserving unrelated work.
2. Implement focused changes and run relevant local checks. Review and commit only task changes. Follow Conventional Commits: `<type>[optional scope]: <description>` (for example, `feat:`, `fix:`, `docs:`, or `chore:`).
3. Push the branch when authorized. For straightforward setup work, open a regular PR after implementation and local checks are complete; no draft PR is needed. Use drafts only when early review would help.
4. Link the issue in the PR and move it to In review. Describe the delivered behavior and verification; distinguish local checks from CI results.
5. Address review feedback and rerun relevant checks after changes.
6. Merge when acceptance criteria, review, and required checks pass, within the authorized scope. Use a closing reference such as `Closes #1` when the PR fully resolves the issue.
7. Update local main without overwriting remaining work. Verify the resulting revision and issue/PR states, then move the issue to Done.

## Boundaries

Follow the user's authorization for GitHub changes, pushing, and merging; this document does not grant it. Do not bypass configured checks. Merge does not deploy the application; releases and deployment are separate decisions.
