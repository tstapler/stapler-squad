# Stapler Squad — Feature Overview

## Dashboard

See all your AI agents at a glance. Each row shows status and last activity, and you can add diff, branch, agent and memory columns.

![Dashboard](../assets/demo-recording/01-dashboard.png)

---

## Live Terminal Streaming

Full xterm.js terminal per session with real-time output streaming. Attach and reprompt any agent without leaving the browser.

**Drag-and-drop file upload** — drag one or more files (images, logs, configs, anything) from your OS file manager onto the terminal of a live session. A "Drop to attach" overlay appears while you hover; on release each file is uploaded sequentially through `POST /api/v1/upload-image` (the same path as the toolbar file picker) and its absolute path is inserted into the terminal input. Desktop only: it is disabled on touch-only devices and for read-only sessions, and pane-reorder drags are ignored.

---

## Browser Element Inspector

Click an element in an agent's live browser view to inspect it. Linux only, and off by default: needs the `browser-passthrough` flag, Chrome, Xvfb, x11vnc and xdotool.

In the **Browser** tab, click **Inspect**, then click any element. Stapler Squad queries Chrome over CDP and shows the element's cropped screenshot, `outerHTML` (truncated to 8 KB) and key computed CSS (display, position, width, height, color, background-color, font-size, font-family, border, margin, padding). **Send to Agent** types a `[Browser Inspector] Element at (x, y): HTML: … CSS: …` block into the session's terminal input without pressing Enter, so you can add a note before submitting. The screenshot stays in the panel; only text is sent.

- Requires a running Chrome/Chromium with CDP; **Inspect** is disabled until the stream is live.
- While Inspect is on, clicks are not forwarded to Chrome; the hover box is an approximation, and the exact element box is known after the click.
- Press `Esc` or **✕ Close** to leave Inspect mode.
- Endpoint: `POST /api/sessions/{id}/inspect-element` with `{"x": int, "y": int}`; returns 503 when CDP is not available for the session.

---

## Files Tab

Browse a session's working directory, open files and search their contents. Read-only by default.

---

## Diff Viewer

Per-session git diff with VCS context. See exactly what each agent has changed before you approve or merge.

---

## Insights

See token use and estimated cost across your sessions, with findings that point at wasteful ones.

---

## Notifications

Real-time alerts when agents need you: pending approvals, questions waiting for input, finished tasks and errors.

---

## Omnibar

Press Ctrl+K or Cmd+K to find a session or start one from a path, URL, alias or saved workflow.

---

## Aliases

Save a directory and program under a name such as `@shop`, group related names, and start a session by typing `@`.

---

## Saved Workflows

Save a prompt with its directory, then run it with an input from the Workflows page or the omnibar, or on a cron schedule.

---

## Instant Search

Type to filter sessions in real time across titles, paths, branches, and tags.

![Instant Search](../assets/demo-recording/02-search-payment.png)

---

## Status Filtering

Filter by status to surface agents that need your attention — spot every `Needs Approval` gate without scrolling through the full list.

![Status Filter](../assets/demo-recording/03-needs-approval.png)

---

## Tag-Based Grouping

Switch between 11 grouping strategies: category, tag, branch, path, program, status, session type, project, workflow, stale, or a flat list. A session appears under each of its tags.

![Group by Tag](../assets/demo-recording/04-group-by-tag.png)

---

## Bulk Actions

Select multiple sessions and act on them together — pause, resume, delete, or tag in one operation.

---

## Review Queue

One list of the sessions waiting on you. Approve or deny a pending tool request, turn it into a rule, or skip the item.

![Review Queue](../assets/demo-recording/05-review-queue.png)

---

## Auto-Approval Rules

100+ built-in rules allow, block or escalate tool requests. Read-only commands, safe git operations, and common dev tasks are allowed out of the box.

![Auto-Approval Rules](../assets/demo-recording/06-rules.png)

---

## Custom Rules

Add your own rules on top of the built-ins. Match a tool, program or command pattern such as `^chmod \+x scripts/`, and choose to allow, block or escalate it.

![Custom Rule](../assets/demo-recording/07-add-rule.png)

---

## Approval Analytics

See how approval requests were decided over time: auto-allow and manual-review rates, a daily breakdown, and the tools and rules that fire most.

---

## History Search

Search your past Claude conversations by title or full text. Date, model and branch filters narrow the metadata list only; the branch shown is the project directory's current branch.

---

## Resume Past Conversations

Open a past conversation, read its recent messages, and resume it in a new session.

---

## Logs Viewer

Live-tail the Stapler Squad application logs in the browser, with a time range picker, level filters, search, a patterns view and export. A paused view does not move: new lines that match your filters are counted and load when you resume.

---

## Config Viewer

View and edit your Claude configuration files in `~/.claude` from Settings, under Config Files.

---

## Parallel Fan-Out

Run one prompt across 2–5 isolated worktree sessions, compare their diffs side by side, and merge the best one.

**Launch.** In the omnibar's creation form (New branch mode), set **Run as variants** to 2–5, fill in the first prompt, and create. A warning ("N sessions will run simultaneously — monitor cost in Insights") appears as soon as N ≥ 2. You can also type `fanout 3: <prompt>` into the omnibar to prefill the count and prompt, then choose the repo. The server rejects counts outside 2–5. Each variant gets its own worktree and branch (`<branch>-vN` when a branch is given), and fan-out sessions are ordinary sessions, so the capacity monitor and quota gate see them like any other.

**Compare.** Launching opens `/fanout?groupId=<id>` (a query param rather than `/fanout/<id>`, because the web app is a static export). Each variant is a column with its status badge and the standard diff viewer.

**Pick the winner.** Click **Pick as winner** on a column and confirm. The winner must be stopped, paused, hibernated, or idle at its prompt; a still-working session is rejected. Its changes are committed and its branch merged into the base branch the group was launched from (that branch must be checked out in the repo), then every other variant is archived. If the merge conflicts, you get an error naming the files and nothing is changed.

## Isolated Git Workspaces

Worktree sessions get their own checkout and branch, so parallel agents don't overwrite each other. Directory sessions work in the folder you choose.

![Final](../assets/demo-recording/08-final.png)
