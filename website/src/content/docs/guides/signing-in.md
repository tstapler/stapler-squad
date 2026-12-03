---
title: 'Sign in through a trusted proxy'
description: 'Sign in to a proxied Stapler Squad UI with the sign-in command, and what the account chip, expiry banner and session-expired overlay do.'
---

# Sign in through a trusted proxy

When Stapler Squad is reached through a reverse proxy and local sign-in is required, anonymous visitors land on the login page instead of the dashboard. You sign in with a one-time link rather than a passkey.

## Sign in with the command

1. Open the UI at the proxy address. The login page shows a sign-in command.
2. Type your workspace name in **Workspace name**. The page remembers it.
3. Choose **Copy command** and run it in a terminal on your computer. The command uses the `work` CLI (`work ssh <workspace> -- ...`), so your computer needs `work` and access to the workspace, and the server must listen on `localhost:8543` there. It prints a link ending in `/auth/local-login?code=...`.
4. Open the link in the same browser that shows the login page. The link works once and expires after 60 seconds; if it fails, run the command again.

On a phone, run the command on a computer, copy the link to the phone, paste it into **Paste the sign-in link** and tap **Open link**. Then check again.

## Account chip and session row

After you sign in, the account chip in the header (900px and wider) and in the navigation drawer footer (above 768px) shows how you signed in and roughly how much time is left. Open it for **Account** and **Sign out**. On a phone, the same session row and **Sign out** are in the More sheet. Sign out ends only your Stapler Squad session.

## Expiry banner

A sign-in session lasts 12 hours. A banner appears 10 minutes before it ends and updates at 2 minutes. It carries the same sign-in command, so you can renew without leaving the page.

## Session-expired overlay

When the session ends, a dialog appears over the page with the sign-in command. You can collapse it to a bar to read what is on screen; run the command and open the link to continue.
