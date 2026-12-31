import { useEffect, useState } from 'react';
import { EditorContent, useEditor } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import Collaboration from '@tiptap/extension-collaboration';
import CollaborationCaret from '@tiptap/extension-collaboration-caret';
import TaskList from '@tiptap/extension-task-list';
import TaskItem from '@tiptap/extension-task-item';
import Placeholder from '@tiptap/extension-placeholder';
import {
  Bold,
  Code,
  Copy,
  Italic,
  ListChecks,
  Lock,
  Strikethrough,
} from 'lucide-react';
import { AnimatedCheck } from '@/components/ui/enso-loader';
import { usePresence } from '@/lib/use-motion';
import { NotesExportMenu } from '../notes-export-menu';

/**
 * Serializes a Tiptap/ProseMirror JSON document into clean Markdown for copy/export & Postgres archive.
 */
function serializeNode(node, indent = '') {
  if (!node) return '';
  switch (node.type) {
    case 'doc':
      return (node.content || []).map((child) => serializeNode(child)).join('\n\n').trim();
    case 'heading': {
      const level = Math.min(6, Math.max(1, node.attrs?.level || 2));
      return `${'#'.repeat(level)} ${serializeInline(node.content)}`;
    }
    case 'paragraph':
      return `${indent}${serializeInline(node.content)}`;
    case 'blockquote':
      return (node.content || [])
        .map((c) => `> ${serializeNode(c)}`)
        .join('\n');
    case 'codeBlock':
      return `\`\`\`\n${serializeInline(node.content)}\n\`\`\``;
    case 'horizontalRule':
      return '---';
    case 'bulletList':
      return (node.content || [])
        .map((item) => `${indent}- ${serializeListItem(item, indent)}`)
        .join('\n');
    case 'orderedList':
      return (node.content || [])
        .map((item, i) => `${indent}${i + 1}. ${serializeListItem(item, indent)}`)
        .join('\n');
    case 'taskList':
      return (node.content || [])
        .map((item) => {
          const checked = item.attrs?.checked ? 'x' : ' ';
          return `${indent}- [${checked}] ${serializeListItem(item, indent)}`;
        })
        .join('\n');
    default:
      return serializeInline(node.content);
  }
}

function serializeListItem(item, indent) {
  if (!item?.content) return '';
  return item.content
    .map((child, idx) =>
      idx === 0 ? serializeNode(child, '') : serializeNode(child, `${indent}  `)
    )
    .join('\n');
}

function serializeInline(nodes) {
  if (!Array.isArray(nodes)) return '';
  return nodes
    .map((n) => {
      if (n.type === 'hardBreak') return '\n';
      if (n.type !== 'text') return serializeInline(n.content);
      let text = n.text || '';
      for (const mark of n.marks || []) {
        if (mark.type === 'code') text = `\`${text}\``;
        else if (mark.type === 'bold') text = `**${text}**`;
        else if (mark.type === 'italic') text = `*${text}*`;
        else if (mark.type === 'strike') text = `~~${text}~~`;
      }
      return text;
    })
    .join('');
}

export function CollaborativeNotesEditor({
  ydoc,
  provider,
  canEdit,
  isLoaded,
  saveState,
  collaboratorCount,
  cursorUser,
  roomName,
  registerMarkdownSerializer,
}) {
  const [copied, setCopied] = useState(false);
  const [hasSelection, setHasSelection] = useState(false);
  const { isMounted: showToolbar, panelRef: toolbarRef } = usePresence(
    Boolean(canEdit && hasSelection),
    { preset: 'popoverUp' }
  );

  const editor = useEditor(
    {
      editable: canEdit,
      extensions: [
        StarterKit.configure({
          undoRedo: false,
        }),
        Collaboration.configure({
          document: ydoc,
        }),
        CollaborationCaret.configure({
          provider,
          user: cursorUser,
        }),
        TaskList,
        TaskItem.configure({
          nested: true,
        }),
        Placeholder.configure({
          placeholder: canEdit
            ? 'Write agenda, decisions, or type [] for a task...'
            : 'Notes will appear here as the host writes...',
        }),
      ],
      editorProps: {
        attributes: {
          class: 'kizuna-notes-prose min-h-full outline-none',
        },
      },
      onSelectionUpdate: ({ editor: ed }) => {
        const { from, to } = ed.state.selection;
        setHasSelection(from !== to);
      },
    },
    [ydoc, provider]
  );

  useEffect(() => {
    if (!editor || editor.isDestroyed) return;
    editor.setEditable(canEdit);
    if (!canEdit) setHasSelection(false);
  }, [editor, canEdit]);

  useEffect(() => {
    if (!editor || editor.isDestroyed || !cursorUser) return;
    editor.chain().updateUser(cursorUser).run();
  }, [editor, cursorUser]);

  useEffect(() => {
    if (!editor || editor.isDestroyed) return undefined;
    registerMarkdownSerializer(() =>
      editor.isDestroyed ? '' : serializeNode(editor.getJSON())
    );
    return () => registerMarkdownSerializer(null);
  }, [editor, registerMarkdownSerializer]);

  const getMarkdown = () =>
    editor && !editor.isDestroyed ? serializeNode(editor.getJSON()) : '';

  const handleCopy = () => {
    const md = getMarkdown();
    if (!md) return;
    navigator.clipboard
      ?.writeText(md)
      ?.then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1800);
      })
      .catch(() => {});
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {/* Quiet editorial header */}
      <div className="flex items-center justify-between gap-2 border-b border-[var(--rule)] px-4 py-2.5">
        <div className="flex min-w-0 items-center gap-2 text-xs text-[var(--ink2)]">
          {!canEdit ? (
            <span className="inline-flex items-center gap-1.5 text-[var(--ink2)]">
              <Lock className="h-3 w-3" />
              <span>View only</span>
            </span>
          ) : saveState === 'saving' ? (
            <span>Saving…</span>
          ) : saveState === 'error' ? (
            <span className="text-[var(--red-text)]">Sync retry pending</span>
          ) : saveState === 'saved' ? (
            <span>Saved</span>
          ) : (
            <span>Shared notes</span>
          )}
          {collaboratorCount > 1 && (
            <>
              <span aria-hidden="true">&middot;</span>
              <span className="tabular-nums">{collaboratorCount} here</span>
            </>
          )}
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={handleCopy}
            className="flex h-7 cursor-pointer items-center gap-1 px-2 text-xs text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)]"
            title="Copy notes as Markdown"
          >
            {copied ? (
              <>
                <AnimatedCheck className="h-3 w-3 text-[var(--ok)]" />
                <span>Copied</span>
              </>
            ) : (
              <>
                <Copy className="h-3 w-3" />
                <span>Copy</span>
              </>
            )}
          </button>
          <NotesExportMenu
            getMarkdown={getMarkdown}
            title="Meeting Notes"
            subtitle={roomName || ''}
            filenameBase={roomName || 'kizuna'}
            variant="compact"
          />
        </div>
      </div>

      {/* Quiet editorial paper surface with floating selection toolbar (zero layout shift) */}
      <div className="relative min-h-0 flex-1">
        <div className="h-full overflow-y-auto px-5 py-4">
          {!isLoaded ? (
            <p className="text-xs text-[var(--ink2)]">Loading notes…</p>
          ) : (
            <EditorContent editor={editor} className="min-h-full" />
          )}
        </div>

        {showToolbar && editor && !editor.isDestroyed && (
          <div
            ref={toolbarRef}
            role="toolbar"
            aria-label="Text formatting"
            className="absolute bottom-3 left-1/2 z-20 flex -translate-x-1/2 origin-bottom items-center gap-0.5 border border-[var(--rule-strong)] bg-[var(--s1)] px-1.5 py-1 shadow-lg"
          >
            {[
              {
                label: 'Bold',
                icon: Bold,
                active: editor.isActive('bold'),
                run: () => editor.chain().focus().toggleBold().run(),
              },
              {
                label: 'Italic',
                icon: Italic,
                active: editor.isActive('italic'),
                run: () => editor.chain().focus().toggleItalic().run(),
              },
              {
                label: 'Strikethrough',
                icon: Strikethrough,
                active: editor.isActive('strike'),
                run: () => editor.chain().focus().toggleStrike().run(),
              },
              {
                label: 'Inline code',
                icon: Code,
                active: editor.isActive('code'),
                run: () => editor.chain().focus().toggleCode().run(),
              },
              {
                label: 'Task checklist',
                icon: ListChecks,
                active: editor.isActive('taskList'),
                run: () => editor.chain().focus().toggleTaskList().run(),
              },
            ].map(({ label, icon: Icon, active, run }) => (
              <button
                key={label}
                type="button"
                onMouseDown={(e) => {
                  e.preventDefault();
                  run();
                }}
                aria-label={label}
                aria-pressed={active}
                title={label}
                className={`flex h-7 w-7 cursor-pointer items-center justify-center transition-colors ${
                  active
                    ? 'bg-[var(--ink)] text-[var(--bg)]'
                    : 'text-[var(--ink2)] hover:bg-[var(--s2)] hover:text-[var(--ink)]'
                }`}
              >
                <Icon className="h-3.5 w-3.5" />
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
