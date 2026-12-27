"use client";

import { ModalFrame, ModalBlurb, ModalHeading } from "@/components/ui/ModalFrame";
import { AutoDecision } from "@/gen/session/v1/types_pb";
import { RULE_TEMPLATES, type RuleTemplate } from "@/lib/ruleTemplates";
import {
  dialog, dialogTitle, dialogSubtitle, grid,
  card, cardIcon, cardTitle, cardDesc, cardDecision, footer, scratchLink,
} from "./TemplateLibrary.css";

function decisionLabel(d: AutoDecision): string {
  switch (d) {
    case AutoDecision.ALLOW: return "Auto-Allow";
    case AutoDecision.DENY: return "Auto-Deny";
    default: return "Escalate";
  }
}

interface TemplateLibraryProps {
  open: boolean;
  onClose: () => void;
  onSelect: (template: RuleTemplate) => void;
}

export function TemplateLibrary({ open, onClose, onSelect }: TemplateLibraryProps) {
  return (
    <ModalFrame open={open} onClose={onClose} size="lg" described testIds={{ panel: "template-library" }}>
      <div className={dialog}>
        <ModalHeading className={dialogTitle}>Start from a template</ModalHeading>
        <ModalBlurb className={dialogSubtitle}>
          Select a starting point. All fields can be edited before saving.
        </ModalBlurb>

        <div className={grid}>
          {RULE_TEMPLATES.map((tpl) => (
            <button
              key={tpl.id}
              className={card}
              onClick={() => { onSelect(tpl); onClose(); }}
            >{/* analytics-exempt */}
              <span className={cardIcon}>{tpl.icon}</span>
              <span className={cardTitle}>{tpl.title}</span>
              <span className={cardDesc}>{tpl.description}</span>
              <span className={cardDecision}>{decisionLabel(tpl.decision)}</span>
            </button>
          ))}
        </div>

        <div className={footer}>
          <button className={scratchLink} onClick={onClose}>{/* analytics-exempt */}
            Start from scratch instead
          </button>
        </div>
      </div>
    </ModalFrame>
  );
}
