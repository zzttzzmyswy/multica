// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { maskInlineMathForEmStrong, matchSingleDollarMathAt } from './math'
import { preprocessIssueIdentifiers } from './issue-identifiers'

describe('matchSingleDollarMathAt', () => {
  it.each([
    ['$\\text{BW}_{\\text{DDR}}$', 0, '\\text{BW}_{\\text{DDR}}'],
    ['$C_{\\text{TIU}}$', 0, 'C_{\\text{TIU}}'],
    ['$B^*$', 0, 'B^*'],
    ['$B^* \\approx \\mathbf{89}$', 0, 'B^* \\approx \\mathbf{89}'],
    ['带宽$\\text{BW}$测试', 2, '\\text{BW}'],
    ['**固定开销 $T_{\\text{oh}}$ / 拐点 $B^*$**', 7, 'T_{\\text{oh}}'],
    ['Price $\\$5 + \\$3 = \\$8$ total', 6, '\\$5 + \\$3 = \\$8'],
    ['Line break $a\\\\$ ok', 11, 'a\\\\'],
    ['Italic _$x$_ ok', 8, 'x'],
    ['Ratio $x$/$y$', 6, 'x'],
    ['Ratio $x$/$y$', 10, 'y'],
  ])('matches valid single-dollar math in %j at %i', (text, index, expected) => {
    const match = matchSingleDollarMathAt(text, index)
    expect(match).not.toBeNull()
    expect(match?.expression).toBe(expected)
  })

  it.each([
    ['Revenue ≈ $120/mo gross (~$85 net of fees)', 10],
    ['Revenue increased from $100~$120 in Q1', 23],
    ['Budget is $50 and $60', 10],
    ['European 100$, 200$', 12],
    ['Currency US$100 to US$200', 11],
    ['echo $HOME/$PATH', 5],
    ['PATH=$HOME/bin:$PATH', 5],
    ['echo "$HOME" "$PATH"', 6],
    ['echo "${HOME}/${PATH}"', 6],
    ['echo $A/$_VAR', 5],
    ['Budget $100（$\\alpha$）', 7],
    ['Costs $100 when $x = 1$', 6],
    ['Spaces $ x + y $', 7],
    ['Double $$x$$', 7],
    ['Trailing double $x$$', 16],
    ['Escaped \\$x$', 9],
    ['Multiline $x\ny$', 10],
    ['Identifier foo$bar$', 14],
  ])('rejects non-math or boundary-invalid dollar in %j at %i', (text, index) => {
    expect(matchSingleDollarMathAt(text, index)).toBeNull()
  })

  it('respects prevChar when matching from a sliced tail at index 0', () => {
    expect(matchSingleDollarMathAt('$x$', 0, 'o')).toBeNull()
    expect(matchSingleDollarMathAt('$x$', 0, '0')).toBeNull()
    expect(matchSingleDollarMathAt('$x$', 0, '$')).toBeNull()
    expect(matchSingleDollarMathAt('$x$', 0, '宽')).toEqual({ end: 3, expression: 'x' })
    expect(matchSingleDollarMathAt('$x$', 0, ' ')).toEqual({ end: 3, expression: 'x' })
    expect(matchSingleDollarMathAt('$x$', 0, '*')).toEqual({ end: 3, expression: 'x' })
  })
})

describe('maskInlineMathForEmStrong', () => {
  it('masks inner math characters while keeping string length and outer $ intact', () => {
    const input = '**固定开销 $T_{\\text{oh}}$ / 拐点 $B^*$**'
    const masked = maskInlineMathForEmStrong(input)
    expect(masked.length).toBe(input.length)
    expect(masked).toBe('**固定开销 $aaaaaaaaaaaaa$ / 拐点 $aaa$**')
  })

  it('leaves currency and shell text unchanged', () => {
    const input = 'Costs $100~$120 with $HOME/$PATH'
    expect(maskInlineMathForEmStrong(input)).toBe(input)
  })
})

describe('preprocessIssueIdentifiers with strict math ranges', () => {
  it('autolinks issue identifiers between currency amounts while protecting identifiers inside math', () => {
    expect(
      preprocessIssueIdentifiers('Cost $100 for MUL-123 vs $200 and $\\text{DDR-4}$'),
    ).toBe(
      'Cost $100 for [MUL-123](mention://issue/MUL-123) vs $200 and $\\text{DDR-4}$',
    )
  })
})
