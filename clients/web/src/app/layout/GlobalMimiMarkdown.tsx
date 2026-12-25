import type { ReactNode } from 'react';

function safeLinkTarget(value: string): string | null {
  const target = value.trim();
  return /^(https?:\/\/|mailto:)/i.test(target) ? target : null;
}

function renderInline(value: string, keyPrefix: string): ReactNode[] {
  const pattern = /(`[^`]+\`|\*\*[^*]+\*\*|__[^_]+__|~~[^~]+~~|\*[^*]+\*|_[^_]+_|\[[^\]]+\]\([^)]+\))/g;
  const output: ReactNode[] = [];
  let cursor = 0;
  let index = 0;

  for (const match of value.matchAll(pattern)) {
    const token = match[0];
    const start = match.index ?? 0;
    if (start > cursor) output.push(value.slice(cursor, start));
    const key = `${keyPrefix}-inline-${index++}`;

    if (token.startsWith('`') && token.endsWith('`')) {
      output.push(<code className="global-mimi__inline-code" key={key}>{token.slice(1, -1)}</code>);
    } else if ((token.startsWith('**') && token.endsWith('**')) || (token.startsWith('__') && token.endsWith('__'))) {
      output.push(<strong key={key}>{renderInline(token.slice(2, -2), key)}</strong>);
    } else if (token.startsWith('~~') && token.endsWith('~~')) {
      output.push(<del key={key}>{renderInline(token.slice(2, -2), key)}</del>);
    } else if ((token.startsWith('*') && token.endsWith('*')) || (token.startsWith('_') && token.endsWith('_'))) {
      output.push(<em key={key}>{renderInline(token.slice(1, -1), key)}</em>);
    } else {
      const link = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(token);
      const href = link ? safeLinkTarget(link[2]) : null;
      if (link && href) {
        output.push(<a href={href} key={key} target="_blank" rel="noreferrer noopener">{link[1]}</a>);
      } else {
        output.push(token);
      }
    }
    cursor = start + token.length;
  }

  if (cursor < value.length) output.push(value.slice(cursor));
  return output;
}

function splitTableRow(line: string): string[] {
  return line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((cell) => cell.trim());
}

function isTableSeparator(line: string | undefined): boolean {
  return Boolean(line && /^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)+\|?\s*$/.test(line));
}

function isHorizontalRule(line: string): boolean {
  return /^\s*(?:-{3,}|_{3,}|\*{3,})\s*$/.test(line);
}

function listStart(line: string): { ordered: boolean; marker: string; text: string } | null {
  const ordered = /^\s*(\d+)\.\s+(.*)$/.exec(line);
  if (ordered) return { ordered: true, marker: ordered[1], text: ordered[2] };
  const unordered = /^\s*[-*+]\s+(.*)$/.exec(line);
  return unordered ? { ordered: false, marker: '', text: unordered[1] } : null;
}

function isBlockStart(lines: string[], index: number): boolean {
  const line = lines[index] ?? '';
  return /^\s{0,3}#{1,6}\s+/.test(line)
    || /^\s{0,3}(`{3,}|~{3,})/.test(line)
    || /^\s*>/.test(line)
    || isHorizontalRule(line)
    || Boolean(listStart(line))
    || isTableSeparator(lines[index + 1] ?? '');
}

function renderBlocks(value: string, keyPrefix = 'mimi-md'): ReactNode[] {
  const lines = value.replace(/\r\n?/g, '\n').split('\n');
  const output: ReactNode[] = [];
  let index = 0;
  let blockIndex = 0;

  while (index < lines.length) {
    const line = lines[index];
    const key = `${keyPrefix}-block-${blockIndex++}`;
    if (!line.trim()) {
      index += 1;
      continue;
    }

    const fence = /^\s{0,3}(`{3,}|~{3,})\s*([\w+-]*)\s*$/.exec(line);
    if (fence) {
      const marker = fence[1];
      const codeLines: string[] = [];
      index += 1;
      const closingFence = new RegExp(`^\\s{0,3}${marker[0]}{${marker.length},}\\s*import type { ReactNode } from 'react';

function safeLinkTarget(value: string): string | null {
  const target = value.trim();
  return /^(https?:\/\/|mailto:)/i.test(target) ? target : null;
}

function renderInline(value: string, keyPrefix: string): ReactNode[] {
  const pattern = /(`[^`]+\`|\*\*[^*]+\*\*|__[^_]+__|~~[^~]+~~|\*[^*]+\*|_[^_]+_|\[[^\]]+\]\([^)]+\))/g;
  const output: ReactNode[] = [];
  let cursor = 0;
  let index = 0;

  for (const match of value.matchAll(pattern)) {
    const token = match[0];
    const start = match.index ?? 0;
    if (start > cursor) output.push(value.slice(cursor, start));
    const key = `${keyPrefix}-inline-${index++}`;

    if (token.startsWith('`') && token.endsWith('`')) {
      output.push(<code className="global-mimi__inline-code" key={key}>{token.slice(1, -1)}</code>);
    } else if ((token.startsWith('**') && token.endsWith('**')) || (token.startsWith('__') && token.endsWith('__'))) {
      output.push(<strong key={key}>{renderInline(token.slice(2, -2), key)}</strong>);
    } else if (token.startsWith('~~') && token.endsWith('~~')) {
      output.push(<del key={key}>{renderInline(token.slice(2, -2), key)}</del>);
    } else if ((token.startsWith('*') && token.endsWith('*')) || (token.startsWith('_') && token.endsWith('_'))) {
      output.push(<em key={key}>{renderInline(token.slice(1, -1), key)}</em>);
    } else {
      const link = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(token);
      const href = link ? safeLinkTarget(link[2]) : null;
      if (link && href) {
        output.push(<a href={href} key={key} target="_blank" rel="noreferrer noopener">{link[1]}</a>);
      } else {
        output.push(token);
      }
    }
    cursor = start + token.length;
  }

  if (cursor < value.length) output.push(value.slice(cursor));
  return output;
}

function splitTableRow(line: string): string[] {
  return line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((cell) => cell.trim());
}

function isTableSeparator(line: string | undefined): boolean {
  return Boolean(line && /^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)+\|?\s*$/.test(line));
}

function isHorizontalRule(line: string): boolean {
  return /^\s*(?:-{3,}|_{3,}|\*{3,})\s*$/.test(line);
}

function listStart(line: string): { ordered: boolean; marker: string; text: string } | null {
  const ordered = /^\s*(\d+)\.\s+(.*)$/.exec(line);
  if (ordered) return { ordered: true, marker: ordered[1], text: ordered[2] };
  const unordered = /^\s*[-*+]\s+(.*)$/.exec(line);
  return unordered ? { ordered: false, marker: '', text: unordered[1] } : null;
}

function isBlockStart(lines: string[], index: number): boolean {
  const line = lines[index] ?? '';
  return /^\s{0,3}#{1,6}\s+/.test(line)
    || /^\s{0,3}(`{3,}|~{3,})/.test(line)
    || /^\s*>/.test(line)
    || isHorizontalRule(line)
    || Boolean(listStart(line))
    || isTableSeparator(lines[index + 1] ?? '');
}

function renderBlocks(value: string, keyPrefix = 'mimi-md'): ReactNode[] {
  const lines = value.replace(/\r\n?/g, '\n').split('\n');
  const output: ReactNode[] = [];
  let index = 0;
  let blockIndex = 0;

  while (index < lines.length) {
    const line = lines[index];
    const key = `${keyPrefix}-block-${blockIndex++}`;
    if (!line.trim()) {
      index += 1;
      continue;
    }

    const fence = /^\s{0,3}(`{3,}|~{3,})\s*([\w+-]*)\s*$/.exec(line);
    if (fence) {
      const marker = fence[1];
      const codeLines: string[] = [];
      index += 1;
);
      while (index < lines.length && !closingFence.test(lines[index])) {
        codeLines.push(lines[index]);
        index += 1;
      }
      if (index < lines.length) index += 1;
      output.push(<pre className="global-mimi__code-block" key={key}><code className={fence[2] ? `language-${fence[2]}` : undefined}>{codeLines.join('\n')}</code></pre>);
      continue;
    }

    const heading = /^\s{0,3}(#{1,6})\s+(.*?)(?:\s+#+)?\s*$/.exec(line);
    if (heading) {
      const level = heading[1].length;
      const content = renderInline(heading[2], key);
      const headingProps = { className: 'global-mimi__markdown-heading' };
      if (level === 1) output.push(<h1 key={key} {...headingProps}>{content}</h1>);
      else if (level === 2) output.push(<h2 key={key} {...headingProps}>{content}</h2>);
      else if (level === 3) output.push(<h3 key={key} {...headingProps}>{content}</h3>);
      else if (level === 4) output.push(<h4 key={key} {...headingProps}>{content}</h4>);
      else if (level === 5) output.push(<h5 key={key} {...headingProps}>{content}</h5>);
      else output.push(<h6 key={key} {...headingProps}>{content}</h6>);
      index += 1;
      continue;
    }

    if (isHorizontalRule(line)) {
      output.push(<hr className="global-mimi__markdown-rule" key={key} />);
      index += 1;
      continue;
    }

    if (/^\s*>/.test(line)) {
      const quoted: string[] = [];
      while (index < lines.length && /^\s*>/.test(lines[index])) {
        quoted.push(lines[index].replace(/^\s*>\s?/, ''));
        index += 1;
      }
      output.push(<blockquote className="global-mimi__markdown-quote" key={key}>{renderBlocks(quoted.join('\n'), key)}</blockquote>);
      continue;
    }

    if (index + 1 < lines.length && isTableSeparator(lines[index + 1])) {
      const headers = splitTableRow(line);
      index += 2;
      const rows: string[][] = [];
      while (index < lines.length && lines[index].includes('|') && lines[index].trim()) {
        rows.push(splitTableRow(lines[index]));
        index += 1;
      }
      output.push(
        <div className="global-mimi__table-wrap" key={key}>
          <table className="global-mimi__table">
            <thead><tr>{headers.map((cell, cellIndex) => <th key={cellIndex}>{renderInline(cell, `${key}-h-${cellIndex}`)}</th>)}</tr></thead>
            <tbody>{rows.map((row, rowIndex) => <tr key={rowIndex}>{headers.map((_, cellIndex) => <td key={cellIndex}>{renderInline(row[cellIndex] ?? '', `${key}-${rowIndex}-${cellIndex}`)}</td>).concat(row.slice(headers.length).map((cell, extraIndex) => <td key={`extra-${extraIndex}`}>{renderInline(cell, `${key}-${rowIndex}-x-${extraIndex}`)}</td>))}</tr>)}</tbody>
          </table>
        </div>,
      );
      continue;
    }

    const list = listStart(line);
    if (list) {
      const items: Array<{ text: string; checked?: boolean }> = [];
      while (index < lines.length) {
        const item = listStart(lines[index]);
        if (!item || item.ordered !== list.ordered) break;
        const task = /^\[([ xX])\]\s*(.*)$/.exec(item.text);
        items.push(task ? { text: task[2], checked: task[1].toLowerCase() === 'x' } : { text: item.text });
        index += 1;
      }
      const children = items.map((item, itemIndex) => (
        <li key={itemIndex}>
          {item.checked !== undefined && <input type="checkbox" checked={item.checked} readOnly aria-label={item.checked ? 'Completed task' : 'Incomplete task'} />}
          {renderInline(item.text, `${key}-item-${itemIndex}`)}
        </li>
      ));
      if (list.ordered) output.push(<ol className="global-mimi__markdown-list" start={Number(list.marker) || 1} key={key}>{children}</ol>);
      else output.push(<ul className="global-mimi__markdown-list" key={key}>{children}</ul>);
      continue;
    }

    const paragraph: string[] = [line.trim()];
    index += 1;
    while (index < lines.length && lines[index].trim() && !isBlockStart(lines, index)) {
      paragraph.push(lines[index].trim());
      index += 1;
    }
    output.push(<p className="global-mimi__markdown-paragraph" key={key}>{renderInline(paragraph.join(' '), key)}</p>);
  }

  return output;
}

export function GlobalMimiMarkdown({ content }: { content: string }) {
  if (!content.trim()) return null;
  return <div className="global-mimi__markdown">{renderBlocks(content)}</div>;
}
