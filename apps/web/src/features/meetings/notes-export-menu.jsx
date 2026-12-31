import { useEffect, useRef, useState } from 'react';
import { ChevronDown, Download, FileText, Printer } from 'lucide-react';
import { useMagneticListHover, usePresence } from '@/lib/use-motion';

function escapeHtml(text) {
  return String(text || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function formatInlineMarkdown(raw) {
  let html = escapeHtml(raw);
  html = html.replace(/`([^`]+)`/g, '<code>$1</code>');
  html = html.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  html = html.replace(/~~([^~]+)~~/g, '<s>$1</s>');
  html = html.replace(/\*([^*]+)\*/g, '<em>$1</em>');
  return html;
}

function markdownToPrintableHtml(markdown) {
  const lines = String(markdown || '').replace(/\r\n/g, '\n').split('\n');
  const out = [];
  let inCode = false;
  let codeLines = [];

  for (const line of lines) {
    if (line.trim().startsWith('```')) {
      if (inCode) {
        out.push(`<pre><code>${escapeHtml(codeLines.join('\n'))}</code></pre>`);
        codeLines = [];
        inCode = false;
      } else {
        inCode = true;
      }
      continue;
    }
    if (inCode) {
      codeLines.push(line);
      continue;
    }

    const trimmed = line.trim();
    if (!trimmed) {
      out.push('<div class="spacer"></div>');
      continue;
    }
    if (trimmed === '---') {
      out.push('<hr />');
      continue;
    }
    const headingMatch = /^(#{1,3})\s+(.*)$/.exec(trimmed);
    if (headingMatch) {
      const level = headingMatch[1].length;
      out.push(`<h${level}>${formatInlineMarkdown(headingMatch[2])}</h${level}>`);
      continue;
    }
    const taskMatch = /^-\s+\[([ xX])\]\s+(.*)$/.exec(trimmed);
    if (taskMatch) {
      const checked = taskMatch[1].toLowerCase() === 'x';
      out.push(
        `<div class="task${checked ? ' done' : ''}"><span class="box">${
          checked ? '☑' : '☐'
        }</span><span>${formatInlineMarkdown(taskMatch[2])}</span></div>`
      );
      continue;
    }
    const bulletMatch = /^[-*]\s+(.*)$/.exec(trimmed);
    if (bulletMatch) {
      out.push(`<div class="bullet">• ${formatInlineMarkdown(bulletMatch[1])}</div>`);
      continue;
    }
    const quoteMatch = /^>\s+(.*)$/.exec(trimmed);
    if (quoteMatch) {
      out.push(`<blockquote>${formatInlineMarkdown(quoteMatch[1])}</blockquote>`);
      continue;
    }
    out.push(`<p>${formatInlineMarkdown(trimmed)}</p>`);
  }

  if (inCode && codeLines.length > 0) {
    out.push(`<pre><code>${escapeHtml(codeLines.join('\n'))}</code></pre>`);
  }
  return out.join('\n');
}

function downloadNotesMarkdown(markdown, filenameBase = 'meeting') {
  if (!markdown) return;
  const slug = String(filenameBase || 'meeting')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '');
  const blob = new Blob([`${markdown.trim()}\n`], {
    type: 'text/markdown;charset=utf-8',
  });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `${slug || 'meeting'}-notes.md`;
  a.click();
  URL.revokeObjectURL(url);
}

function printNotesAsPdf({ title, subtitle, markdown }) {
  if (!markdown) return;
  const iframe = document.createElement('iframe');
  iframe.setAttribute('aria-hidden', 'true');
  iframe.style.position = 'fixed';
  iframe.style.right = '0';
  iframe.style.bottom = '0';
  iframe.style.width = '0';
  iframe.style.height = '0';
  iframe.style.border = '0';
  document.body.appendChild(iframe);

  const doc = iframe.contentWindow?.document;
  if (!doc) {
    iframe.remove();
    return;
  }

  const safeTitle = escapeHtml(title || 'Meeting Notes');
  const safeSubtitle = escapeHtml(subtitle || '');
  const bodyHtml = markdownToPrintableHtml(markdown);

  doc.open();
  doc.write(`<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
  <title>${safeTitle} — Notes</title>
  <style>
    @page { margin: 20mm; }
    body {
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      color: #1A1715;
      line-height: 1.6;
      font-size: 13px;
      max-width: 720px;
      margin: 0 auto;
    }
    header {
      border-bottom: 1px solid #CFC6B5;
      padding-bottom: 12px;
      margin-bottom: 18px;
    }
    header h1 {
      font-size: 22px;
      font-weight: 600;
      margin: 0;
      letter-spacing: -0.02em;
    }
    header .meta {
      margin-top: 4px;
      font-size: 12px;
      color: #524B43;
    }
    main h1 { font-size: 18px; margin: 16px 0 6px; }
    main h2 { font-size: 15px; margin: 14px 0 4px; }
    main h3 { font-size: 13.5px; margin: 12px 0 4px; }
    main p { margin: 6px 0; }
    main .spacer { height: 6px; }
    main .bullet { margin: 4px 0 4px 12px; }
    main .task { display: flex; gap: 6px; margin: 4px 0 4px 6px; }
    main .task.done { color: #524B43; text-decoration: line-through; }
    main blockquote {
      border-left: 2px solid #8A8276;
      margin: 8px 0;
      padding-left: 12px;
      color: #524B43;
    }
    main code {
      background: #F3EEE4;
      padding: 1px 4px;
      font-size: 12px;
    }
    main pre {
      background: #F3EEE4;
      border: 1px solid #CFC6B5;
      padding: 10px;
      overflow-x: auto;
    }
    main hr {
      border: none;
      border-top: 1px solid #CFC6B5;
      margin: 14px 0;
    }
  </style>
</head>
<body>
  <header>
    <h1>${safeTitle}</h1>
    ${safeSubtitle ? `<div class="meta">${safeSubtitle}</div>` : ''}
  </header>
  <main>${bodyHtml}</main>
</body>
</html>`);
  doc.close();

  const cleanup = () => {
    window.setTimeout(() => iframe.remove(), 500);
  };
  if (iframe.contentWindow) {
    iframe.contentWindow.onafterprint = cleanup;
    iframe.contentWindow.focus();
    iframe.contentWindow.print();
    window.setTimeout(cleanup, 60_000);
  } else {
    cleanup();
  }
}

/**
 * Compact 2-option Export menu: Save as PDF (formatted print) & Markdown (.md).
 */
export function NotesExportMenu({
  getMarkdown,
  title,
  subtitle = '',
  filenameBase = 'meeting',
  variant = 'default', // 'default' | 'compact' | 'primary'
  align = 'right',
  dropUp = false,
}) {
  const [open, setOpen] = useState(false);
  const menuRef = useRef(null);
  const menuHover = useMagneticListHover({ duration: 0.16 });
  const { isMounted, panelRef } = usePresence(open, {
    preset: dropUp ? 'popoverUp' : 'popoverDown',
    onExited: menuHover.hide,
  });

  useEffect(() => {
    if (!open) return undefined;
    const handlePointerDown = (e) => {
      if (menuRef.current && !menuRef.current.contains(e.target)) {
        setOpen(false);
      }
    };
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [open]);

  const handleExportPdf = () => {
    const md = typeof getMarkdown === 'function' ? getMarkdown() : '';
    setOpen(false);
    if (!md) return;
    printNotesAsPdf({ title, subtitle, markdown: md });
  };

  const handleExportMd = () => {
    const md = typeof getMarkdown === 'function' ? getMarkdown() : '';
    setOpen(false);
    if (!md) return;
    downloadNotesMarkdown(md, filenameBase);
  };

  const triggerClass =
    variant === 'compact'
      ? 'flex h-7 cursor-pointer items-center gap-1 px-2 text-xs text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)]'
      : variant === 'primary'
        ? 'btn-hanko flex h-9 cursor-pointer items-center gap-1.5 bg-[var(--ink)] px-3.5 text-xs font-medium text-[var(--bg)] hover:opacity-90'
        : 'btn-hanko flex min-h-[36px] cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-3 py-1 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)]';

  return (
    <div ref={menuRef} className="relative">
      <button
        type="button"
        onClick={() => setOpen((prev) => !prev)}
        aria-haspopup="menu"
        aria-expanded={open}
        className={triggerClass}
      >
        <Download className="h-3.5 w-3.5" />
        <span>Export</span>
        <ChevronDown className="h-3 w-3 opacity-70" />
      </button>

      {isMounted && (
        <div
          ref={panelRef}
          role="menu"
          onPointerLeave={menuHover.hide}
          className={`absolute z-40 w-44 border border-[var(--rule-strong)] bg-[var(--bg)] py-1 shadow-lg ${
            align === 'left' ? 'left-0' : 'right-0'
          } ${
            dropUp
              ? align === 'left'
                ? 'bottom-full mb-1 origin-bottom-left'
                : 'bottom-full mb-1 origin-bottom-right'
              : align === 'left'
                ? 'top-full mt-1 origin-top-left'
                : 'top-full mt-1 origin-top-right'
          }`}
        >
          <div className="relative">
            <div
              ref={menuHover.highlightRef}
              aria-hidden="true"
              className="pointer-events-none absolute inset-x-0 top-0 z-0 bg-[var(--s1)] opacity-0"
            />
            <button
              type="button"
              role="menuitem"
              onClick={handleExportPdf}
              onPointerEnter={(e) => menuHover.moveToRow(e.currentTarget)}
              className="relative z-10 flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left text-xs text-[var(--ink)]"
            >
              <Printer className="h-3.5 w-3.5 text-[var(--ink2)]" />
              <span>Save as PDF</span>
            </button>
            <button
              type="button"
              role="menuitem"
              onClick={handleExportMd}
              onPointerEnter={(e) => menuHover.moveToRow(e.currentTarget)}
              className="relative z-10 flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left text-xs text-[var(--ink)]"
            >
              <FileText className="h-3.5 w-3.5 text-[var(--ink2)]" />
              <span>Markdown (.md)</span>
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
