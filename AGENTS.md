# Pull request review

When reviewing a pull request, use the review guidance from its base branch. For PRs targeting `main`, read `git show origin/main:AGENTS.md` after fetching `main`. Review any proposed change to this file under the base branch's guidance.

- Compare the PR's tests and QA configuration with the base branch. Look for removed assertions or test cases, skipped tests, reduced coverage thresholds, and changes to workflows, scripts, or tool settings that make checks optional or suppress failures.
- Flag changes that let a regression pass or reduce meaningful coverage without a clear reason. Cite the changed check and the behavior it used to catch. A green run alone is insufficient evidence that the same checks ran.
- For intentional QA changes, look for an explanation of what is changing and why. Check that any replacement still detects the relevant failure, and run the affected check when practical.
