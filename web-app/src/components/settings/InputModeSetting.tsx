"use client";
// +feature: settings-input-mode-override

import { useInputModeOverride, type InputModeOverride } from "@/lib/hooks/useInputModeOverride";
import {
  container,
  sectionTitle,
  sectionDescription,
  optionRow,
  optionButton,
  optionButtonActive,
  optionLabel,
  optionDescription,
} from "./InputModeSetting.css";

const OPTIONS: { value: InputModeOverride; label: string; description: string }[] = [
  {
    value: "auto",
    label: "Auto-detect (recommended)",
    description: "Hide the on-screen keyboard row by default when a mouse or trackpad is detected, and collapse the toolbar in narrow panes. Your own keyboard toggle always wins.",
  },
  {
    value: "desktop",
    label: "Always compact",
    description: "Always hide the on-screen keyboard row and keep the toolbar collapsed by default.",
  },
  {
    value: "touch",
    label: "Always touch-optimized",
    description: "Always show the on-screen keyboard row, even if a mouse is detected.",
  },
];

/** Settings > Appearance — override for mouse+keyboard-on-mobile detection. */
export function InputModeSetting() {
  const { inputModeOverride, setInputModeOverride } = useInputModeOverride();

  return (
    <div className={container}>
      <div>
        <h3 className={sectionTitle}>Terminal Input Mode</h3>
        <p className={sectionDescription}>
          Controls whether the terminal starts compact (no on-screen keyboard row) when a mouse or
          trackpad is attached. Touch screens without one keep the keyboard row.
        </p>
      </div>
      <div className={optionRow} role="radiogroup" aria-label="Terminal input mode">
        {OPTIONS.map((opt) => {
          const isActive = inputModeOverride === opt.value;
          return (
            <button
              key={opt.value}
              role="radio"
              aria-checked={isActive}
              className={`${optionButton}${isActive ? ` ${optionButtonActive}` : ""}`}
              onClick={() => setInputModeOverride(opt.value)}
              data-testid={`input-mode-option-${opt.value}`}
            >{/* analytics-exempt: local display preference */}
              <span className={optionLabel}>{opt.label}</span>
              <span className={optionDescription}>{opt.description}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}
