/**
 * Math node schemas and Markdown codecs, without the KaTeX NodeViews, so the
 * collaboration server can parse and serialize documents in Node.
 */
import { Node, mergeAttributes } from "@tiptap/core";
import { matchSingleDollarMathAt } from "@multica/ui/markdown/math";

export const InlineMathSchema = Node.create({
  name: "inlineMath",
  group: "inline",
  inline: true,
  atom: true,
  selectable: true,

  addAttributes() {
    return {
      expression: {
        default: "",
        rendered: false,
      },
    };
  },

  parseHTML() {
    return [
      {
        tag: 'span[data-type="inline-math"]',
        getAttrs: (el) => ({
          expression: (el as HTMLElement).getAttribute("data-expression") ?? "",
        }),
      },
    ];
  },

  renderHTML({ node, HTMLAttributes }) {
    return [
      "span",
      mergeAttributes(HTMLAttributes, {
        "data-type": "inline-math",
        "data-expression": node.attrs.expression,
      }),
      node.attrs.expression,
    ];
  },

  // Strict single-dollar inline math parsed from Markdown using the same
  // Pandoc-style delimiter rules as the readonly renderers. No typing input
  // rule is registered so typing currency like `$100~$120` stays literal.
  markdownTokenizer: {
    name: "inlineMath",
    level: "inline" as const,
    start(src: string) {
      return src.indexOf("$");
    },
    tokenize(src: string, tokens: Array<{ raw?: string }> = []) {
      if (!src.startsWith("$")) return undefined;
      const prevRaw = tokens[tokens.length - 1]?.raw;
      const prevChar = prevRaw ? prevRaw[prevRaw.length - 1] : undefined;
      const match = matchSingleDollarMathAt(src, 0, prevChar);
      if (!match) return undefined;
      return {
        type: "inlineMath",
        raw: src.slice(0, match.end),
        attributes: { expression: match.expression },
      };
    },
  },

  parseMarkdown: (token: any, helpers: any) => {
    return helpers.createNode("inlineMath", token.attributes);
  },

  renderMarkdown: (node: any) => {
    const expression = String(node.attrs?.expression ?? "");
    return `$${expression}$`;
  },
});

export const BlockMathSchema = Node.create({
  name: "blockMath",
  group: "block",
  atom: true,
  code: true,
  defining: true,
  isolating: true,
  selectable: true,

  addAttributes() {
    return {
      expression: {
        default: "",
        rendered: false,
      },
    };
  },

  parseHTML() {
    return [
      {
        tag: 'div[data-type="block-math"]',
        getAttrs: (el) => ({
          expression: (el as HTMLElement).getAttribute("data-expression") ?? "",
        }),
      },
    ];
  },

  renderHTML({ node, HTMLAttributes }) {
    return [
      "div",
      mergeAttributes(HTMLAttributes, {
        "data-type": "block-math",
        "data-expression": node.attrs.expression,
      }),
      node.attrs.expression,
    ];
  },

  markdownTokenizer: {
    name: "blockMath",
    level: "block" as const,
    start(src: string) {
      return src.search(/^\$\$/m);
    },
    tokenize(src: string) {
      if (!src.startsWith("$$")) return undefined;
      const match = src.match(/^\$\$[ \t]*\n?([\s\S]+?)\n?\$\$(?:\n|$)/);
      if (!match) return undefined;
      return {
        type: "blockMath",
        raw: match[0],
        attributes: { expression: match[1] ?? "" },
      };
    },
  },

  parseMarkdown: (token: any, helpers: any) => {
    return helpers.createNode("blockMath", token.attributes);
  },

  renderMarkdown: (node: any) => {
    const expression = String(node.attrs?.expression ?? "");
    return `$$\n${expression}\n$$`;
  },
});
