const MAX_LENGTH = 160;

// The first sentence of a Markdown text as plain text; empty when it has only headings, tables and code.
export const firstSentence = (markdown: string): string => {
  const paragraph = markdown
    .replace(/^\s*(```|~~~)[\s\S]*?(^\s*\1|$(?![\s\S]))/gm, '')
    .replace(/^\s*(#{1,6}\s.*|([-*_]\s*){3,})$/gm, '\n')
    .split(/\n\s*\n/)
    .map((part) => part.trim())
    .find((part) => part && !part.startsWith('|'));
  if (!paragraph) {
    return '';
  }

  const text = paragraph
    // Of a list, the first item.
    .split(/\n\s*(?=(?:[-*+]|\d+[.)])\s)/)[0]
    .replace(/^\s*(>\s*)*(([-*+]|\d+[.)])\s+)?/gm, '')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\*|`|__|~~/g, '')
    .replace(/\s+/g, ' ')
    .trim();
  const sentence = text.match(/^.*?[.!?](?=\s|$)/)?.[0] ?? text;

  return sentence.length > MAX_LENGTH
    ? `${sentence.slice(0, MAX_LENGTH - 1).trimEnd()}…`
    : sentence;
};
