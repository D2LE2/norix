# Hand-over of session_01Ab93dZ8HnQbDT5WTioYTt3, 2027-01-01 23:25 UTC

It stopped because another session was working. Nothing here is merged, and this branch is never merged.

**Ready to go on**
- #814 (#739, arm64): every check is green on `a768ed16`. Merge it when `main` is green after #816. It closes #739; its evidence is in the PR.
- `chore/470-next`: #675 with everything of `main` up to #811, and #814. It is a fast-forward of `chore/470-prepare-v1.0.0`. Merge `main` (#816), and then, in its root:
  `python3 gate.py <sha of main> <run of CI of main> <run of Chaos nightly on main>` writes the evidence in both release gates. Look at the diff, run `scripts/check-docs.py`, change "Last review" and the commit in `STAGE0_RC1_CHECKLIST` (EN, ES), and push to `chore/470-prepare-v1.0.0`. The body of #675 still names `3de4ab4` and says that the screens of the sandboxes wait for approval: both are old.
- Start *Chaos nightly* by hand on the last commit of `main`. With #814 it has a job for arm64.

**Evidence that exists already**
- Security checklist, with the code of `main` plus #814: https://github.com/D2LE2/norix/actions/runs/53190250801 (all as expected; only the `agent` has the Docker socket; the script is `stage0.sh`). It was before #816.
- An hour of load with 32 nodes and 100 apps: https://github.com/D2LE2/norix/actions/runs/53190981752 (0 errors, 68 MiB the panel, 272 MiB PostgreSQL). Before #816 too.
- Security review of the apps that stop: in a comment of #742. Decisions 53 to 63 are in the comment of #740. Row 3 of that review says 2,048 connections for each app: in the Docker install that is true only since #816.

**Left to do**
- Comment of #470 (id 8184634269): the new text is `comment-470-8184634269.md`. Replace `@SHA@` and `@RUN@`.
- #742 and the epic #355: say what is closed. Both stay open: real servers (#595), and ADR-008 waits for the owner.
- Comment in #470 "Verificación final de la 1.0.0". I compared the open issues with the code. What is missing in each one:

| Issue | Missing | Who |
|---|---|---|
| #327 | Real accounts of GitHub and GitLab | Owner |
| #416, #450 | Publish the SDKs: names and accounts of PyPI and npm | Owner |
| #420 | A new person follows the guide in less than 10 minutes | A person |
| #441 | A real AI assistant uses the MCP server | Owner |
| #475, #738, #355 | Accept ADR 009, 010, 011, 013 and 008. #738 also needs two providers and a large database | Owner, real servers |
| #476, and the last point of #795 | A review by people from outside | People from outside |
| #481, #485 | An outside service with an account. In #481, also decide about the output of the sandboxes (decision 28 of #740) | Owner |
| #483, #491 | Real AWS, and Google Cloud for #491 with a panel on public https | Owner |
| #647 | The key of a real model | Owner |
| #779 | A real server with Ubuntu 26.04 | Real server |
| #595 | All of it | Real servers |
| #338, #383, #422, #453, #470, #740, #741, #742 | They wait for the ones above | |

Closed in this session: #798, #802, #808, #812, #815, #357, #359, #725, #360, #362, #363. No TODO, and no test is skipped in CI that a guide promises. I did not look at every old branch commit by commit: their work arrived in `main` with squash merges.
