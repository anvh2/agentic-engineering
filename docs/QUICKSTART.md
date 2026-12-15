# Quick start: your first reviewed change

You need a Mac, git, and Claude Code installed and signed in (run `claude` once in a terminal). Codex CLI is optional; part 2 adds it.

## Part 1: Claude writes, Claude reviews

### 1. Install

There is no prebuilt download yet. Build the app once with Go 1.26.12+, Node 22+ and Xcode Command Line Tools; the commands are in the README's Quick start. The app lands in `app/build/bin/AgenticEngineering.app`.

To keep a first try away from your real data, start it with a scratch data folder:

```sh
mkdir -p ~/antra-try
AE_DATA_DIR=~/antra-try app/build/bin/AgenticEngineering.app/Contents/MacOS/AgenticEngineering
```

<!-- TODO(owner): once releases exist, replace this with the download and the first-open step for an unnotarized app. -->

### 2. Check your agents

Open Antra. The Overview checks Claude Code and Codex without running a model. If Claude Code shows **Sign-in needed**, run the command it shows in a terminal and press **Check again**. Codex is optional: with Claude Code ready, the Overview shows Codex as optional.

### 3. Create a project and link a repository

Press **+ Create project**, give it a name, then **Link repository** and pick a git repository with at least one commit. Use a scratch clone for your first try.

### 4. Connect engineering knowledge

On **Get started**, press **Connect** next to *Connect engineering knowledge*. In Engineering DNA choose **Connect source**, keep the GitHub URL that is already filled in (`https://github.com/anvh2/engineering-knowledge`) and press **Sync repository**.

This imports the Developer and Reviewer roles and the engineering standards agents follow. An issue cannot start without it.

### 5. Add a Developer and a Reviewer

Team › **+ New agent** twice:

| Name | Username | Role | Harness |
|---|---|---|---|
| Dev | dev | Developer | Claude |
| Review | review | Reviewer | Claude |

Both can be Claude; they just have to be two agents.

### 6. Optional: set a budget

Settings › Budget. Start with **Warn only**. "Stop before the next turn" refuses Codex turns because Codex reports no cost.

### 7. Write an issue

**+ New issue**. Describe the change and how you will judge it: the Reviewer checks the work against this text and nothing else. Assign Dev as assignee and Review as reviewer.

### 8. Start it

Move the issue to **In Progress**. Antra makes a worktree under `<repo>/.worktrees/`, runs the Developer, then the Reviewer. If the Reviewer requests changes, the Developer gets the findings and tries again, up to three rounds.

### 9. Read the review and accept

When the issue is **In Review**, open it: the review shows the verdict, the findings and what the Reviewer checked. Press **Accept** and pick a delivery:

- **Local commits** puts the reviewed change on a branch in your repository. Good for a first try.
- **Keep isolated** leaves it in the worktree.
- **Pull requests** opens a draft pull request after you authorize the push.

Nothing is pushed unless you choose it.

## Part 2: Claude writes, Codex checks

1. Install Codex CLI and run `codex login`.
2. Press **Check again** on the Overview.
3. Team › **+ New agent**: Name *Codex review*, Role *Reviewer*, Harness *Codex*.
4. On your next issue, pick *Codex review* as reviewer.

A different vendor reviewing is the setting that changed the result in the [benchmark](../benchmarks/native-vs-antra/report.md).

<!-- TODO(owner): link a public sample repository with a ready issue here. -->

## If something goes wrong

| You see | Do this |
|---|---|
| "connect engineering knowledge before running the issue" | Step 4 |
| The Role list in New agent is empty | Step 4, then reopen New agent |
| "Choose a reviewer other than the assignee" | Pick two different agents |
| Claude Code: *Sign-in not verified* | Run `claude auth status` in a terminal, then Check again |
| A Codex turn is refused for budget | Settings › Budget › Warn only |

Data lives in your user configuration folder under `agentic-engineering/v2`. Set `AE_DATA_DIR` to use another folder.
