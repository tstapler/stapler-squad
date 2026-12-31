import type { PlainAskChoice, PlainAskQuestion, PlainGuidanceRequest } from "@/lib/api/guidanceApi";

// Invented content, shaped like the server's (domain.AskQuestion.Choices writes these labels and effects).

const choice = (value: string, label: string, effect = "", preselectable = true): PlainAskChoice => ({ value, label, effect, preselectable });
const notNow = (effect = "Nothing changes.") => choice("not_now", "Not now", effect);

const question = (q: Partial<PlainAskQuestion> & Pick<PlainAskQuestion, "id" | "kind" | "prompt" | "choices">): PlainAskQuestion => ({
  why: "",
  evidence: "",
  recommended: [],
  ...q,
});

const waive = (n: number, prompt: string, recommended: string): PlainAskQuestion =>
  question({
    id: `ac${n}`,
    kind: "waive_criterion",
    prompt,
    criterion: n - 1,
    recommended: [recommended],
    choices: [
      choice("waive", "Waive", `Criterion ${n} is waived and no longer blocks completion.`, false),
      choice("keep", "Keep", `Criterion ${n} stays required and is not asked about again while its text is unchanged.`),
      notNow(),
    ],
  });

const row = (p: Partial<PlainGuidanceRequest> & Pick<PlainGuidanceRequest, "id">): PlainGuidanceRequest => ({
  scope: "backlog-item",
  sessionUuid: "",
  questionText: p.ask?.title ?? "",
  questionType: "short-answer",
  options: [],
  answer: "",
  status: "pending",
  createdAt: { seconds: 1_790_000_000 },
  answeredAt: undefined,
  askVersion: p.ask ? 1 : 0,
  ...p,
});

export const waiverRow = row({
  id: "ask-waivers",
  itemId: "item-jules",
  ask: {
    title: "Jules settings page: close out acceptance criteria",
    context: {
      markdown: "Review failed on 2 criteria. ![status](https://example.com/badge.png)\n\nSee [the run](https://example.com/run) or [this](javascript:alert(1)).",
      diff: "@@ new file @@\n+export default function JulesSettingsPage() {}\n-// removed",
      links: ["https://github.com/example/repo/pull/2211", "file:///etc/passwd"],
    },
    questions: [waive(1, "The page exists and its spec passes 4/4", "waive"), waive(3, "Settings form is usable at 390px", "keep")],
  },
});

export const choicesRow = row({
  id: "ask-choices",
  scope: "session",
  sessionUuid: "session-cache",
  ask: {
    title: "queue-snapshot-cache: 3 choices before I finish",
    questions: [
      question({
        id: "ttl",
        kind: "single",
        prompt: "How stale may the queue snapshot be?",
        why: "Shorter means more CPU on the live instance.",
        recommended: ["30 seconds"],
        choices: [choice("5 seconds", "5 seconds"), choice("30 seconds", "30 seconds"), notNow("")],
      }),
      question({
        id: "followups",
        kind: "multi",
        prompt: "Which follow-ups should I file?",
        recommended: ["Flaky test", "Leaked goroutine"],
        choices: [choice("Flaky test", "Flaky test"), choice("Leaked goroutine", "Leaked goroutine"), choice("Rename", "Rename"), notNow("")],
      }),
      question({ id: "banner", kind: "text", prompt: "What should the stale banner say?", choices: [notNow("")] }),
    ],
  },
});

export const planRow = row({
  id: "ask-plan",
  itemId: "item-tmux",
  ask: {
    title: "Plan review: keep tmux alive across restarts",
    questions: [
      question({
        id: "plan",
        kind: "plan_review",
        prompt: "Approve this plan?",
        why: "Implementation starts only after approval.",
        recommended: ["approve"],
        choices: [
          choice("approve", "Approve plan", "The plan is approved and work can start.", false),
          choice("revise", "Send back", "The plan is rejected with your comment."),
          notNow(),
        ],
      }),
    ],
  },
});

export const dispositionRow = row({
  id: "ask-stale",
  itemId: "item-xterm",
  ask: {
    title: "Bump xterm: PR idle for 19 days",
    questions: [
      question({
        id: "st",
        kind: "item_disposition",
        prompt: "Close it, or retry on current main?",
        recommended: ["close"],
        choices: [
          choice("close", "Close item", "The item is closed without further work.", false),
          choice("retry", "Retry", "Work on the item is started again."),
          notNow(),
        ],
      }),
    ],
  },
});

/** Older-format rows: the server's escalations and every row written before asks existed. */
export const legacyYesNoRow = row({
  id: "old-yesno",
  itemId: "item-old",
  questionText: "Should the retry be automatic?",
  questionType: "yes-no",
});
export const legacyWaiverRow = row({
  id: "old-waiver",
  itemId: "item-old",
  questionText: "[Owner action] [waive criterion 2] Needs real credentials.",
  questionType: "multiple-choice",
  options: ["Waive criterion 2", "Keep it"],
});
export const legacyTextRow = row({ id: "old-text", itemId: "item-old", questionText: "What name should the flag have?" });

export const mirroredRow = row({
  id: "mirrored",
  scope: "session",
  sessionUuid: "session-mirror",
  questionText: "Which database?",
  source: "ask_user_question_hook",
  questions: [{ question: "Which database?", header: "DB", multiSelect: false, options: [{ label: "SQLite", description: "" }] }],
});

export const allRows = [waiverRow, choicesRow, planRow, dispositionRow, legacyYesNoRow, legacyWaiverRow, legacyTextRow, mirroredRow];
