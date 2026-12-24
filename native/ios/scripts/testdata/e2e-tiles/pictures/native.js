// pictures — a picture whose own bytes are known only a while after the view
// is drawn: its small copy stands in its box until then, and in the viewer a
// tap opens (docs/native.md §Images).
import { html, render, native } from '/vendor/xb-native.js';

let src = '';
const paint = () => render(html`
  <screen title="Pictures" style="scroll">
    <stack gap="m">
      <text style="footnote">${src ? 'the picture is there' : 'its small copy'}</text>
      <image src=${src} low="board-small.png" w=${1600} h=${900} alt="The board" preview/>
      <text>Under the board</text>
      <message role="user" text="A photo" files=${[{ name: 'board.png', mime: 'image/png', src: 'board.png', w: 1600, h: 900 }]}/>
      <text style="footnote" tone="muted">${native.supports('image', 2) && native.supports('message', 3) ? 'image 2, message 3' : 'an older app'}</text>
    </stack>
  </screen>`);
paint();
setTimeout(() => { src = 'board.png'; paint(); }, 12000);
