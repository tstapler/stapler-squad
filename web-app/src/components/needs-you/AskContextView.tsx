"use client";

import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { PlainAsk } from "@/lib/api/guidanceApi";
import * as styles from "./needsYou.css";

/** Agent-written links are limited to http and https. */
export const safeUrl = (url: string): string => (/^https?:\/\//i.test(url) ? url : "");

function ExternalLink({ href, children }: { href?: string; children?: React.ReactNode }) {
  if (!href) return <span>{children}</span>;
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className={styles.link}>
      {children}
    </a>
  );
}

/** Shown after link text that is not the address itself, so the text cannot hide where it goes. */
function Destination({ href, text }: { href?: string; text: React.ReactNode }) {
  if (!href || String(text) === href) return null;
  return <span> ({/^https?:\/\/(?:[^/?#@]*@)?([^/?#]*)/i.exec(href)?.[1]})</span>;
}

const diffLine = (line: string) => (line.startsWith("+") ? styles.diffAdd : line.startsWith("-") ? styles.diffDel : styles.diffLine);

/** The context attached to an ask. Images are never loaded: their alt text stands in. */
export function AskContextView({ context }: { context: NonNullable<PlainAsk["context"]> }) {
  const links = (context.links ?? []).filter(safeUrl);
  return (
    <div className={styles.context} data-testid="ask-context">
      {links.length > 0 && (
        <div className={styles.links}>
          {links.map((l) => (
            <ExternalLink key={l} href={l}>
              {l.replace(/^https?:\/\//i, "")}
            </ExternalLink>
          ))}
        </div>
      )}
      {context.markdown && (
        <div className={styles.markdown}>
          <ReactMarkdown
            remarkPlugins={[remarkGfm]}
            urlTransform={safeUrl}
            components={{
              img: ({ alt }) => <span>[image not loaded{alt ? `: ${alt}` : ""}]</span>,
              a: ({ href, children }) => (
                <>
                  <ExternalLink href={href}>{children}</ExternalLink>
                  <Destination href={href} text={children} />
                </>
              ),
            }}
          >
            {context.markdown}
          </ReactMarkdown>
        </div>
      )}
      {context.diff && (
        <details className={styles.details}>
          <summary className={styles.summary}>Diff</summary>
          <pre className={styles.diff}>
            {context.diff.split("\n").map((line, i) => (
              <span key={i} className={diffLine(line)}>
                {line}
              </span>
            ))}
          </pre>
        </details>
      )}
    </div>
  );
}
