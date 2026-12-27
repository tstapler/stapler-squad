# Workflows

A workflow is a reusable preset for starting a session with a fixed prompt, directory and model, for example a "design doc session". Instead of re-entering the same options, you run the workflow and supply only the varying input.

## Create and Run

Open [Workflows](/workflows) to create, edit and run them. The prompt can include an `{{input}}` placeholder that is filled in when you run it. The target directory must be an absolute path, such as `/home/you/code/api`; `~` is not expanded.

- Press **Run** on the Workflows page. With `{{input}}` in the prompt or the input template, a dialog asks for the input and accepts images.
- In the omnibar, type `@slug your input` and press **Enter**.

Workflows can also be created and run by agents through the `create_workflow` and `run_workflow` MCP tools.

## Schedules

Tick **Enable scheduled runs**, then set the schedule with **Simple** (for example daily at 03:00) or **Advanced** (a five-field cron expression). Times use the server's local time zone.

- A scheduled run has no input, so do not use `{{input}}` in a scheduled workflow.
- The workflow form has no auto-approval setting, but the chosen program and your session defaults can still skip permission prompts. Otherwise requests go through your approval rules and the Review Queue.
- Runs missed while the server was stopped are not replayed.
