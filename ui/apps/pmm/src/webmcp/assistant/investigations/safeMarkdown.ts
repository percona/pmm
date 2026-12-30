import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';

interface MarkdownNode {
  type: string;
  url?: string;
  alt?: string | null;
  identifier?: string;
  children?: MarkdownNode[];
  position?: { start: { offset?: number }; end: { offset?: number } };
}

interface Replacement {
  start?: number;
  end?: number;
  text: string;
}

// An image in a link takes two; the rest is for texts written to get past this.
const MAX_PASSES = 5;

const longestFence = (text: string) =>
  Math.max(0, ...(text.match(/`+/g) ?? []).map(({ length }) => length));

// Names and titles from databases and models, which must not become HTML, a link or an image where this is pasted.
export const plain = (text: string) =>
  text.replace(/\s+/g, ' ').replace(/[\\<[\]]/g, '\\$&');

export const code = (text: string) => {
  const longest = longestFence(text);
  const fence = '`'.repeat(longest + 1);
  const pad = longest > 0 ? ' ' : '';
  return `${fence}${pad}${text.replace(/\s+/g, ' ')}${pad}${fence}`;
};

const parse = (markdown: string) => {
  let tree: MarkdownNode = { type: 'root' };
  const keepTree = () => (root: MarkdownNode) => {
    tree = root;
  };
  Markdown({ children: markdown, remarkPlugins: [remarkGfm, keepTree] });
  return tree;
};

const flatten = (node: MarkdownNode): MarkdownNode[] => [
  node,
  ...(node.children ?? []).flatMap(flatten),
];

const isOutside = (url: string) =>
  !URL.canParse(url, location.origin) ||
  new URL(url, location.origin).origin !== location.origin;

const findReplacements = (markdown: string): Replacement[] => {
  const tree = parse(markdown);
  const addresses = new Map(
    flatten(tree)
      .filter(({ type }) => type === 'definition')
      // The first definition of a name counts.
      .reverse()
      .map(({ identifier, url }) => [identifier, url])
  );

  const visit = (node: MarkdownNode): Replacement[] => {
    const { type, alt, identifier, children = [], position } = node;
    const url = node.url ?? addresses.get(identifier) ?? '';
    const start = position?.start.offset;
    const end = position?.end.offset;

    if (type === 'html') {
      return [{ start, end, text: code(markdown.slice(start, end)) }];
    }
    if (type === 'image' || type === 'imageReference') {
      return [{ start, end, text: `${plain(alt ?? '')} (${code(url)})` }];
    }
    if (type === 'definition' && isOutside(url)) {
      return [{ start, end, text: '' }];
    }
    if ((type === 'link' || type === 'linkReference') && isOutside(url)) {
      const label = markdown.slice(
        children[0]?.position?.start.offset ?? end,
        children.at(-1)?.position?.end.offset ?? end
      );
      const isAddress = [label, `http://${label}`, `mailto:${label}`].includes(
        url
      );
      return [
        {
          start,
          end,
          text: isAddress ? code(label) : `${label} (${code(url)})`,
        },
      ];
    }
    return children.flatMap(visit);
  };
  return visit(tree);
};

// The same Markdown without images, HTML and links out of this PMM: their addresses stay as code.
// It takes the whole document, because an unclosed code block in one part changes how the next ones read.
export const toSafeMarkdown = (markdown: string) => {
  let safe = markdown;
  for (let pass = 0; pass < MAX_PASSES; pass++) {
    const replacements = findReplacements(safe);
    if (replacements.length === 0) {
      return safe;
    }
    if (replacements.some(({ start }) => start === undefined)) {
      break;
    }
    safe = replacements.reduceRight(
      (text, { start, end, text: replacement }) =>
        `${text.slice(0, start)}${replacement}${text.slice(end)}`,
      safe
    );
  }
  const fence = '`'.repeat(Math.max(3, longestFence(markdown) + 1));
  return `${fence}\n${markdown}\n${fence}\n`;
};
