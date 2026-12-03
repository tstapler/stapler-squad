# Workflows

A workflow is a reusable preset for starting a session with a fixed prompt, directory and model, for example a "design doc session". Instead of re-entering the same options, you run the workflow and supply only the varying input.

## Create and Run

Open [Workflows](/workflows) to create, edit and run them. The prompt can include an `{{input}}` placeholder that is filled in when you run it.

- Press **Run** on the Workflows page. With `{{input}}` in the prompt, a dialog asks for the input and accepts images.
- In the omnibar, type `@slug your input` and press **Enter**.

Workflows can also be created and run by agents through the `create_workflow` and `run_workflow` MCP tools.

## Schedules

Enter a five-field cron expression and tick **Enable scheduled runs**. Times use the server's local time zone.

- A scheduled run has no input, so do not use `{{input}}` in a scheduled workflow.
- A workflow cannot turn on auto-approval. Permission requests go through your approval rules and the Review Queue. Your session defaults still apply.
- Runs missed while the server was stopped are not replayed.
