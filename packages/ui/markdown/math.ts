/**
 * Strict single-dollar inline math (`$...$`) matching and remark integration.
 *
 * Shared single source of truth across:
 *   - readonly Markdown renderers (`RichContent` and `@multica/ui/markdown`)
 *   - preprocessing range scans (`linkify`, `issue-identifiers`, `highlight-match`)
 *   - table source span extraction (`rich-table-model`)
 *   - Tiptap / collaboration Markdown codec (`InlineMathSchema` + `marked`)
 *
 * Rules (Pandoc `tex_math_dollars` semantics tightened for currency, shell
 * variables, and CJK-adjacent prose):
 *   - Single `$` only (`$$...$$` stays with `remark-math` / `BlockMathSchema`).
 *   - Opening `$` must not be escaped, preceded by `$`, or preceded by an ASCII
 *     alphanumeric `[A-Za-z0-9]` (blocks `foo$bar$`, `100$, 200$`, `US$100`
 *     while allowing CJK-adjacent prose like `带宽$\text{BW}$`).
 *   - Opening `$` must not be followed by whitespace, line ending, or `$`.
 *   - Body is non-empty, single-line (no `\r` / `\n`), and contains no unescaped
 *     `$` (escaped `\$` inside TeX such as `$\$5$` is allowed).
 *   - Closing `$` must not be preceded by whitespace.
 *   - Closing `$` must not be followed by:
 *       - `$` (`$x$$`)
 *       - ASCII alphanumeric `[A-Za-z0-9]` (blocks currency `$120...~$85`,
 *         `$100~$120`, `$50 and $60` and shell vars `$HOME/$PATH`, `"$A" "$B"`)
 *       - `{` (blocks shell `${HOME}/${PATH}`)
 *       - `\` followed by `[A-Za-z]` (blocks `$100（$\alpha$）` mis-pairing while
 *         still permitting CommonMark trailing-backslash hard line breaks)
 *       - `_` followed by `[A-Za-z0-9_]` (blocks `$A/$_VAR` while still
 *         permitting underscore emphasis `_$x$_`)
 */

const DOLLAR = 36; // '$'
const BACKSLASH = 92; // '\\'
const UNDERSCORE = 95; // '_'
const OPEN_BRACE = 123; // '{'

function isAsciiDigitCode(code: number | null): boolean {
  return code !== null && code >= 48 && code <= 57;
}

function isAsciiAlphaCode(code: number | null): boolean {
  return (
    code !== null &&
    ((code >= 65 && code <= 90) || (code >= 97 && code <= 122))
  );
}

function isAsciiAlnumCode(code: number | null): boolean {
  return isAsciiDigitCode(code) || isAsciiAlphaCode(code);
}

function isAsciiIdentCharCode(code: number | null): boolean {
  return isAsciiAlnumCode(code) || code === UNDERSCORE;
}

function isLineEndingCode(code: number | null): boolean {
  return (
    code === null ||
    code === 10 ||
    code === 13 ||
    code === -5 ||
    code === -4 ||
    code === -3
  );
}

function isWhitespaceCode(code: number | null): boolean {
  if (code === null) return false;
  // Micromark uses negative codes for line endings (-5..-3), horizontal tab
  // (-1), and virtual space (-2).
  if (code <= 0) return true;
  if (code === 9 || code === 10 || code === 13 || code === 32) return true;
  if (code < 128) return false;
  return /\s/.test(String.fromCodePoint(code));
}

function canPrecedeOpenDollar(prevCode: number | null): boolean {
  if (prevCode === null) return true;
  if (prevCode === DOLLAR) return false;
  return !isAsciiAlnumCode(prevCode);
}

function canFollowCloseDollar(
  nextCode: number | null,
  afterNextCode: number | null,
): boolean {
  if (nextCode === null) return true;
  if (nextCode === DOLLAR) return false;
  if (isAsciiAlnumCode(nextCode)) return false;
  if (nextCode === OPEN_BRACE) return false;
  if (nextCode === BACKSLASH && isAsciiAlphaCode(afterNextCode)) return false;
  if (nextCode === UNDERSCORE && isAsciiIdentCharCode(afterNextCode)) {
    return false;
  }
  return true;
}

function isEscaped(text: string, index: number): boolean {
  let slashCount = 0;
  for (let i = index - 1; i >= 0 && text.charCodeAt(i) === BACKSLASH; i--) {
    slashCount++;
  }
  return slashCount % 2 === 1;
}

export interface SingleDollarMathMatch {
  /** Exclusive end offset in `text` (just past the closing `$`). */
  end: number;
  /** Raw LaTeX expression between the single `$` delimiters. */
  expression: string;
}

/**
 * Try to match a strict single-dollar inline math span starting at `index`.
 * When `index === 0`, callers that only have a sliced tail (such as `marked`
 * inline tokenizers) can supply `prevChar` for the preceding-character check.
 */
export function matchSingleDollarMathAt(
  text: string,
  index: number,
  prevChar?: string,
): SingleDollarMathMatch | null {
  if (index < 0 || index >= text.length || text.charCodeAt(index) !== DOLLAR) {
    return null;
  }

  let prevCode: number | null = null;
  if (index > 0) {
    if (isEscaped(text, index)) return null;
    prevCode = text.charCodeAt(index - 1);
  } else if (prevChar && prevChar.length > 0) {
    prevCode = prevChar.charCodeAt(prevChar.length - 1);
  }

  if (!canPrecedeOpenDollar(prevCode)) return null;

  const firstIdx = index + 1;
  if (firstIdx >= text.length) return null;
  const firstCode = text.codePointAt(firstIdx) ?? null;
  if (firstCode === null || firstCode === DOLLAR || isWhitespaceCode(firstCode)) {
    return null;
  }

  let backslashStreak = 0;
  let lastWasWhitespace = false;

  for (let j = firstIdx; j < text.length; ) {
    const code = text.codePointAt(j)!;
    const step = code > 0xffff ? 2 : 1;

    if (code === 10 || code === 13) {
      return null;
    }

    if (code === BACKSLASH) {
      backslashStreak++;
      lastWasWhitespace = false;
      j += step;
      continue;
    }

    if (code === DOLLAR) {
      if (backslashStreak % 2 === 1) {
        // Escaped `\$` inside TeX expression (e.g. `$\$5$`).
        backslashStreak = 0;
        lastWasWhitespace = false;
        j += step;
        continue;
      }

      // Unescaped `$`: either a valid closer or an immediate abort so an
      // earlier currency/shell `$` cannot swallow a later valid `$...$`.
      if (lastWasWhitespace) return null;

      const nextCode = j + 1 < text.length ? text.charCodeAt(j + 1) : null;
      const afterNextCode = j + 2 < text.length ? text.charCodeAt(j + 2) : null;
      if (!canFollowCloseDollar(nextCode, afterNextCode)) return null;

      return {
        end: j + 1,
        expression: text.slice(firstIdx, j),
      };
    }

    backslashStreak = 0;
    lastWasWhitespace = isWhitespaceCode(code);
    j += step;
  }

  return null;
}

/**
 * Mask strict single-dollar inline math spans for `marked`'s `emStrongMask`
 * hook so `_` and `*` inside TeX (such as `**固定开销 $T_{\text{oh}}$ / 拐点 $B^*$**`)
 * never interfere with Markdown emphasis matching. Outer `$` delimiters and
 * string length are preserved verbatim.
 */
export function maskInlineMathForEmStrong(src: string): string {
  if (!src.includes("$")) return src;

  let out = "";
  let cursor = 0;
  let i = src.indexOf("$");
  while (i !== -1) {
    const match = matchSingleDollarMathAt(src, i);
    if (match) {
      out += src.slice(cursor, i);
      out += "$" + "a".repeat(match.end - i - 2) + "$";
      cursor = match.end;
      i = src.indexOf("$", match.end);
    } else {
      i = src.indexOf("$", i + 1);
    }
  }
  if (cursor === 0) return src;
  return out + src.slice(cursor);
}

// Minimal structural types for the micromark tokenizer contract so this module
// carries zero direct imports of transitive micromark utility packages.
type MicromarkState = (code: number | null) => MicromarkState | undefined;

interface MicromarkEffects {
  enter(type: string): unknown;
  exit(type: string): unknown;
  consume(code: number | null): void;
  check(
    construct: MicromarkConstruct,
    ok: MicromarkState,
    nok: MicromarkState,
  ): MicromarkState;
}

interface MicromarkTokenizeContext {
  previous: number | null;
  events: ReadonlyArray<readonly [string, { type: string }, ...unknown[]]>;
}

interface MicromarkConstruct {
  name?: string;
  add?: "before" | "after";
  partial?: boolean;
  previous?: (this: MicromarkTokenizeContext, code: number | null) => boolean;
  tokenize: (
    this: MicromarkTokenizeContext,
    effects: MicromarkEffects,
    ok: MicromarkState,
    nok: MicromarkState,
  ) => MicromarkState;
}

const backslashAlphaConstruct: MicromarkConstruct = {
  partial: true,
  tokenize(effects, ok, nok) {
    return function start(code) {
      if (code !== BACKSLASH) return nok(code);
      effects.enter("mathTextCheck");
      effects.consume(code);
      effects.exit("mathTextCheck");
      return function next(nextCode) {
        return isAsciiAlphaCode(nextCode) ? ok(nextCode) : nok(nextCode);
      };
    };
  },
};

const underscoreIdentConstruct: MicromarkConstruct = {
  partial: true,
  tokenize(effects, ok, nok) {
    return function start(code) {
      if (code !== UNDERSCORE) return nok(code);
      effects.enter("mathTextCheck");
      effects.consume(code);
      effects.exit("mathTextCheck");
      return function next(nextCode) {
        return isAsciiIdentCharCode(nextCode) ? ok(nextCode) : nok(nextCode);
      };
    };
  },
};

function previousSingleDollar(
  this: MicromarkTokenizeContext,
  code: number | null,
): boolean {
  if (code === DOLLAR) {
    // Allow `$x$` immediately after an escaped `\$` (e.g. `\$$x$`).
    const lastEvent = this.events[this.events.length - 1];
    return lastEvent?.[1]?.type === "characterEscape";
  }
  return canPrecedeOpenDollar(code);
}

const strictSingleDollarConstruct: MicromarkConstruct = {
  name: "strictSingleDollarMathText",
  // Run after `remark-math`'s `mathText({ singleDollarTextMath: false })` so
  // `$$...$$` is always handled by standard `remark-math` first.
  add: "after",
  previous: previousSingleDollar,
  tokenize(effects, ok, nok) {
    let backslashStreak = 0;
    let lastWasWhitespace = false;

    const afterClose: MicromarkState = (code) => {
      if (code === null) return ok(code);
      if (code === DOLLAR || isAsciiAlnumCode(code) || code === OPEN_BRACE) {
        return nok(code);
      }
      if (code === BACKSLASH) {
        return effects.check(backslashAlphaConstruct, nok, ok)(code);
      }
      if (code === UNDERSCORE) {
        return effects.check(underscoreIdentConstruct, nok, ok)(code);
      }
      return ok(code);
    };

    const data: MicromarkState = (code) => {
      if (isLineEndingCode(code)) {
        return nok(code);
      }

      if (code === BACKSLASH) {
        backslashStreak++;
        lastWasWhitespace = false;
        effects.consume(code);
        return data;
      }

      if (code === DOLLAR) {
        if (backslashStreak % 2 === 1) {
          backslashStreak = 0;
          lastWasWhitespace = false;
          effects.consume(code);
          return data;
        }

        if (lastWasWhitespace) {
          return nok(code);
        }

        effects.exit("mathTextData");
        effects.enter("mathTextSequence");
        effects.consume(code);
        effects.exit("mathTextSequence");
        effects.exit("mathText");
        return afterClose;
      }

      backslashStreak = 0;
      lastWasWhitespace = isWhitespaceCode(code);
      effects.consume(code);
      return data;
    };

    const afterOpen: MicromarkState = (code) => {
      if (
        code === null ||
        code === DOLLAR ||
        isLineEndingCode(code) ||
        isWhitespaceCode(code)
      ) {
        return nok(code);
      }
      effects.enter("mathTextData");
      return data(code);
    };

    const start: MicromarkState = (code) => {
      if (code !== DOLLAR) return nok(code);
      // Micromark's `atBreak` ORs `previous` across sibling constructs on `$`
      // (`remark-math`'s `mathText` also listens on `$`), so re-check here.
      if (!previousSingleDollar.call(this, this.previous)) return nok(code);
      effects.enter("mathText");
      effects.enter("mathTextSequence");
      effects.consume(code);
      effects.exit("mathTextSequence");
      return afterOpen;
    };

    return start;
  },
};

/**
 * Micromark syntax extension enabling strict single-dollar inline math.
 * Emits standard `mathText` / `mathTextSequence` / `mathTextData` tokens so
 * `mdast-util-math` (`mathFromMarkdown`) compiles them into `inlineMath` nodes.
 */
export function strictSingleDollarMath(): {
  text: Record<number, MicromarkConstruct>;
} {
  return {
    text: {
      [DOLLAR]: strictSingleDollarConstruct,
    },
  };
}

/**
 * Remark plugin that pairs with `[remarkMath, { singleDollarTextMath: false }]`
 * to enable strict single-dollar inline math without currency or shell-variable
 * false positives.
 */
export function remarkStrictSingleDollarMath(this: {
  data: () => object;
}): void {
  const data = this.data() as { micromarkExtensions?: unknown[] };
  const extensions =
    data.micromarkExtensions ?? (data.micromarkExtensions = []);
  extensions.push(strictSingleDollarMath());
}
