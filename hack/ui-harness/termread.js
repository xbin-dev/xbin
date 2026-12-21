// hack/ui-harness/termread.js — reading a shell's answer off a terminal's
// screen. A pass types `echo "<mark>…]"` and looks for the mark; the screen
// also shows the command it typed — whole, half echoed, or wrapped by the
// terminal in the middle of a word — so the pass types the mark SPLIT
// (`"DEP""123=["`, which the shell joins) and looks for it joined: only the
// shell's output can hold it.

// answerAfter is what follows mark on a screen line, up to the closing
// bracket — null while no line holds the mark with its bracket (the answer
// not printed yet, or printed in part).
function answerAfter(lines, mark) {
  for (const line of lines) {
    const at = (line || '').lastIndexOf(mark);
    if (at < 0) continue;
    const rest = line.slice(at + mark.length), end = rest.indexOf(']');
    if (end >= 0) return rest.slice(0, end);
  }
  return null;
}

module.exports = { answerAfter };
