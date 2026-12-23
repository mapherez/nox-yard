import type { DockerLogEvent as LogLine } from "./api";

const encoder = new TextEncoder();
const MAX_VISIBLE_LOG_BYTES = 8 * 1024 * 1024;
const logSizes = new WeakMap<LogLine, number>();
function logSize(line: LogLine) {
  let bytes = logSizes.get(line);
  if (bytes === undefined) {
    bytes = Math.max(line.text.length * 2, encoder.encode(line.text).byteLength) + 128;
    logSizes.set(line, bytes);
  }
  return bytes;
}
// Docker can split one logical line into multiple transport events. Preserve
// the raw events for export and join only contiguous fragments from one stream.
function logicalLines(lines: LogLine[]) {
  const result: LogLine[] = [];
  for (const line of lines) {
    const previous = result.at(-1);
    if (previous?.lineEnd === false && line.continuation && previous.stream === line.stream)
      result[result.length - 1] = {
        ...previous,
        text: previous.text + line.text,
        lineEnd: line.lineEnd,
      };
    else result.push(line);
  }
  return result;
}

type Block = { events: LogLine[]; start: number; published?: LogLine[] };
export type LogSnapshot = { blocks: LogLine[][]; length: number; fragmented: boolean };
export const emptyLogs: LogSnapshot = { blocks: [], length: 0, fragmented: false };

// Evict raw events in arrival order. Only the head and tail change between
// frames, so the middle blocks keep their search results and React snapshots.
export function logWindow() {
  const blocks: Block[] = [];
  let bytes = 0;
  let fragments = 0;
  const isFragment = (line: LogLine) => line.continuation || line.lineEnd === false;
  return {
    append(line: LogLine) {
      let tail = blocks.at(-1);
      const previous = tail?.events.at(-1);
      const joining =
        previous?.lineEnd === false && line.continuation && previous.stream === line.stream;
      if (!tail || (tail.events.length >= 256 && !joining)) {
        tail = { events: [], start: 0 };
        blocks.push(tail);
      }
      tail.events.push(line);
      tail.published = undefined;
      if (isFragment(line)) fragments++;
      bytes += logSize(line);
      while (bytes > MAX_VISIBLE_LOG_BYTES) {
        const head = blocks[0];
        const removed = head.events[head.start++];
        bytes -= logSize(removed);
        if (isFragment(removed)) fragments--;
        head.published = undefined;
        if (head.start === head.events.length) blocks.shift();
        else if (head.start >= head.events.length / 2) {
          head.events = head.events.slice(head.start);
          head.start = 0;
        }
      }
    },
    snapshot(): LogSnapshot {
      let length = 0;
      const visible = blocks.map((block) => {
        block.published ??= logicalLines(block.events.slice(block.start));
        length += block.published.length;
        return block.published;
      });
      return { blocks: visible, length, fragmented: fragments > 0 };
    },
  };
}

export function logText(lines: LogSnapshot) {
  return lines.blocks
    .map((block) => block.map((line) => line.text + (line.lineEnd === false ? "" : "\n")).join(""))
    .join("");
}

const matchLimit = 2000;
type Hit = { row: number; start: number; end: number };
export function logSearch(query: string) {
  const cache = new WeakMap<LogLine[], Hit[]>();
  const expression = query ? new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "giu") : null;
  function scan(block: LogLine[]) {
    const hits: Hit[] = [];
    if (expression)
      for (const [row, line] of block.entries()) {
        for (const match of line.text.matchAll(expression)) {
          hits.push({ row, start: match.index, end: match.index + match[0].length });
          if (hits.length > matchLimit) return hits;
        }
      }
    return hits;
  }
  return (snapshot: LogSnapshot) => {
    const rows: number[] = [];
    const byRow = new Map<number, { start: number; end: number; index: number }[]>();
    let base = 0;
    if (expression)
      for (const block of snapshot.blocks) {
        let hits = cache.get(block);
        if (!hits) {
          hits = scan(block);
          cache.set(block, hits);
        }
        for (const hit of hits) {
          if (rows.length === matchLimit) return { rows, byRow, count: rows.length, limited: true };
          const row = hit.row + base;
          const parts = byRow.get(row) ?? [];
          parts.push({ start: hit.start, end: hit.end, index: rows.length });
          byRow.set(row, parts);
          rows.push(row);
        }
        base += block.length;
      }
    return { rows, byRow, count: rows.length, limited: false };
  };
}

export function logRows(
  snapshot: LogSnapshot,
  matches: ReturnType<ReturnType<typeof logSearch>>,
  start: number,
  end: number,
) {
  const rows = [];
  let base = 0;
  for (const block of snapshot.blocks) {
    if (base >= end) break;
    for (let i = Math.max(0, start - base); i < block.length && base + i < end; i++) {
      const index = base + i;
      const line = block[i];
      const parts: { text: string; match?: number }[] = [];
      let offset = 0;
      for (const hit of matches.byRow.get(index) ?? []) {
        parts.push(
          { text: line.text.slice(offset, hit.start) },
          { text: line.text.slice(hit.start, hit.end), match: hit.index },
        );
        offset = hit.end;
      }
      parts.push({ text: line.text.slice(offset) });
      rows.push({ index, parts, stream: line.stream, lineEnd: line.lineEnd });
    }
    base += block.length;
  }
  return rows;
}
