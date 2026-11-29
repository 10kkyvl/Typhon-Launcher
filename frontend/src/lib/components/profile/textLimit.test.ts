import { describe, expect, it } from 'vitest';
import { characters, fitAt, fitText } from './textLimit';

describe('the characters of a profile text', () => {
  it('are code points of the NFC form, as the server counts them', () => {
    expect([characters('abc'), characters('😀😀'), characters('é'), characters('é'), characters('')]).toEqual([3, 2, 1, 1, 0]);
  });
});

describe('a text held to its limit', () => {
  it('is left as it is while it fits', () => {
    expect(fitText('ab', 'abc', 3)).toBe('abc');
  });

  it('keeps of a paste what fits, at the place it went in', () => {
    expect(fitText('abEND', 'abxyzEND', 6)).toBe('abxEND');
    expect(fitText('', '😀😀😀', 2)).toBe('😀😀');
  });

  it('never splits an emoji into its halves', () => {
    // '😀' and '😃' share their first UTF-16 unit.
    expect(fitText('a😀', 'a😃😀', 2)).toBe('a😀');
    expect(fitText('😀b', '😀😃b', 2)).toBe('😀b');
  });

  it('starts the common tail on a whole emoji, not on the low half two emoji share', () => {
    // '😀' is D83D DE00 and '🈀' D83C DE00: the tails match from DE00, which is half of a pair.
    expect(fitText('a😀', 'a🈀🈀', 2)).toBe('a🈀');
  });

  it('takes nothing new into a text already past its limit, and lets a deletion through', () => {
    expect(fitText('abcd', 'abcxd', 3)).toBe('abcd');
    expect(fitText('abcde', 'abde', 3)).toBe('abde');
  });

  it('replaces a selection with what of the new text fits', () => {
    expect(fitText('abXYcd', 'ab1234cd', 6)).toBe('ab12cd');
  });

  it('says where what was kept of the new part ends, and nothing when nothing was cut', () => {
    expect([fitAt('abEND', 'abxyzEND', 6), fitAt('', '😀😀😀', 2), fitAt('abcd', 'abcxd', 3), fitAt('ab', 'abc', 3)]).toEqual([
      { text: 'abxEND', end: 3 },
      { text: '😀😀', end: 4 },
      { text: 'abcd', end: 3 },
      { text: 'abc', end: null },
    ]);
  });

  it('counts a letter and its accent as one, even when the accent comes alone', () => {
    expect(fitText('ée', 'éé', 2)).toBe('éé');
    expect(fitText('éé', 'ééx', 2)).toBe('éé');
  });
});
