// separators-chat — a chat between people: the days between the messages and
// where the new ones begin.
import { html, render } from '/vendor/xb-native.js';

const now = Date.now();
const H = 3600000;
render(html`
  <screen title="Launch">
    <transcript follow>
      <separator at=${now - 50 * H}/>
      <message role="assistant" sender="Mo Farah" text="Rollback owner?"/>
      <separator at=${now - 20 * H}/>
      <message role="user" text="Ada has it."/>
      <separator at=${now - H}/>
      <message role="assistant" sender="Mo Farah" text="Status page is written."/>
      <separator text="New" tone="accent"/>
      <message role="assistant" sender="Ada Okafor" text="Then we can go at four."/>
    </transcript>
  </screen>`);
