/**
 * chat/rev.js — the revision of the chat kit this xbind serves (D224): the
 * modules under /vendor/chat/ and the shared ones they stand on.
 *
 * KIT goes up by one whenever the kit gains something a page can import — a
 * module, an export, a behaviour a caller has to be written for. It never
 * goes down and nothing is ever taken away (docs/compat.md rule 3), so "KIT
 * is at least N" means "everything a page written for revision N imports is
 * here".
 *
 * A page that ships apart from xbind (the agent template: its instances are
 * copies in workspaces) imports this module first, guarded, and compares KIT
 * with the revision it was written for before it loads anything else from
 * the kit — on an xbind from before the kit this URL is a 404, and the page
 * says which xbind it needs instead of failing on a missing export.
 *
 *   1  /vendor/chat/md.js; /vendor/bx-md.js gains closedFence, mdEpoch and
 *      onHighlighter; /vendor/chat/blocks.js: the block model (kinds, the
 *      tool record, keys and versions, nesting)
 *   2  /vendor/chat/tools.js: a tool call from its record (the merge of an
 *      agent's events, headline, outcome and state chips, output tail,
 *      diffs, plan approval); /vendor/chat/ask.js: a permission request's
 *      card, a question's form, the slash menu, the composer's words
 *   3  the views: /vendor/chat/views.js (rows, messages, dispatch),
 *      cards.js (tool, subagent, sub-conversation, changes, plan),
 *      asks.js (permission, plan approval, question, sign-in; the element
 *      <bx-chat-form>), composer.js (<bx-chat-composer>), window.js
 *      (ChatWindow), css.js (chatCssText); blocks.js gains the `host` kind,
 *      usageBadge, cached and ChatCtx's readonly, role, rev, state, copy,
 *      openDiff, signin, host; tools.js DIFF_LINES, lineCount, headLines,
 *      diffBody; ask.js stageFiles, fmtSize, ATTACH_LIMITS
 *   4  a second host on the views (the agent template): a tool block's own
 *      words (icon, sub, outcome, args) and a card's line that says what
 *      the call came to; ChatCtx.rowAttrs (a host's hook classes and data
 *      attributes on a block's element); views.js innerView (a nested
 *      block in an element with its key); cards.js argsView, clipView;
 *      a fold is drawn as the host holds it (ChatCtx.isOpen), closed too;
 *      a request's card says who asks what (ask.js permission lead; a perm
 *      block's own `lead`, its `calls` as a list), previews the diff of
 *      the call it is about (ChatCtx.callOf; cards.js diffsView) and takes
 *      a word with a rejection (ChatCtx.rejectWord); a person's own
 *      messages on their side and unlabelled, the agent's with a Copy
 *      (ChatCtx.copyMessage), file chips with a picture and a size; a
 *      notice's icon, tone, md, fold and action (ChatCtx.act); a
 *      sub-conversation's card in a call's words, its request under it;
 *      mdCssText gains headings, lists and the reading colours
 *   5  a plan in the host's words (cards.js planView: the block's title,
 *      meta, note and numbered; an entry's tag), a question's buttons in
 *      the host's words (an ask block's submit and skip; skip '' draws
 *      none), the composer's accessible name (<bx-chat-composer label>)
 *   6  xbin's own slash commands (D316): /vendor/chat/commands.js (the
 *      table — /compact, /clear, /stop, /model, /help and the rest — and
 *      its rules: the menu, what a draft runs, who runs a name, a name
 *      picked, /help); <bx-chat-composer xbinCommands noun agentName>,
 *      its 'bx-chat-command' event and say()
 *   7  a Copy as Markdown by every message, the person's and the agent's
 *      (views.js copyView): the message's markdown source as text/plain
 *      alone; /vendor/chat/copy.js (messageMarkdown, joinParts,
 *      copyMarkdown, COPY_WORDS); ChatCtx.markdownOf and copyText — and
 *      ChatCtx.copyMessage is no longer called
 *   8  the context debugger's entries ("Diagnose context", D355), drawn
 *      where the host has it (ChatCtx.diagnose(block, {at})): a sub-agent's
 *      card (cards.js agentView, and a subagent call's) carries Diagnose
 *      (at 'context'); an agent's message carries Inspect request (at
 *      'request') and Why? (at 'why') after its Copy, in the same row and
 *      its rules (views.js copyView); cards.js DIAGNOSE_WORDS. A host that
 *      doesn't set diagnose draws as before
 *   9  "Show Pretty" (D364): /vendor/chat/pretty.js (openPretty,
 *      prettyButton, drawPretty, PRETTY_WORDS, prettyCssText — a pop-up
 *      that lays a JSON value or a text out for a person, strings as
 *      markdown through md.js) and /vendor/chat/pretty-model.js (its
 *      rules, LIMITS); a card's first row carries the button at its end
 *      (cards.js prettyView, callValue): a tool call (its arguments and
 *      what came back), a subagent's (its input and answer), a
 *      sub-conversation's (its task and answer), a permission request's
 *      raw input (asks.js)
 *  10  several permission requests that wait at once as one approval:
 *      /vendor/chat/permgroup.js (which group, what starts ticked, what
 *      Allow, Deny and an "always" answer and when each is armed: ARM_MS,
 *      a late arrival; a line's `hold` keeps it unticked until it goes —
 *      xbin's own group of the workspace agent's requests holds a body not
 *      yet read), asks.js permGroupView, drawn by permView where the
 *      host sets ChatCtx.permGroup (and where, mayAllow, settledAt); a perm
 *      block's byRule (the session rule that answered it), said on its
 *      settled card. A host that doesn't set permGroup draws as before
 *  11  facts side by side are elements, never joined by a dot: css.js
 *      .bxc-facts (and .bxc-facts.bxc-wrap), /vendor/bx-facts.js's row
 *      under the kit's prefix; blocks.js usageBadge's parts (its facts)
 *      and tip (its tooltip, a sentence), beside text and title as they
 *      were; views.js thoughtTokenWords(n) ("4.3k tokens"), beside
 *      thoughtTokens as it was
 *  12  the images an agent read (D398): a record's `images` (tools.js
 *      mergeTool; blocks.js ToolImage), /vendor/chat/media-model.js (what is
 *      an image by its bytes, the gallery's items, Shelf),
 *      /vendor/chat/media.js (<bx-chat-image>, thumbView, imagesView,
 *      openMedia), media-view.js (Recent media, one image large),
 *      media-css.js; a call's line ends with its picture, small, and its
 *      opened card is the picture; ChatCtx's openImage, loadImage, imageNow
 *      and imageRead, each optional. And a small call laid out in place
 *      (D399): pretty-model.js inlineCall, INLINE, linesOf, bytesOf;
 *      pretty.js inlinePretty, drawPretty's `plain`; pretty-css.js; cards.js inlineOf,
 *      its raw text the fold 'praw' of ChatCtx.isOpen / setOpen. A read's
 *      or a search's text is verbatim, or its adapter's fenced code: never
 *      read as markdown
 *  13  workflows, forks and sub-agents side by side (D409-D411):
 *      /vendor/chat/workflow.js (workflowView, the card of a tool block
 *      that has `workflow`; wfRev, ticking), /vendor/chat/workflow-model.js
 *      (its view in words and numbers, pure: phasesOf, headFacts, lanes,
 *      gistOf, mergeDetail…), workflow-css.js; a record's `workflow` and
 *      `stats` (tools.js mergeTool), a block's `workflow` and `fork`, an
 *      agent block's `tokens` and `fork`; blocks.js markCrowd, crowded,
 *      CROWD (three or more sub-agents started together are a line each
 *      while they work); a sub-agent whose call waits on a person says so;
 *      ChatCtx's stopWorkflow, loadWorkflow, workflowError, agentBlocks and
 *      agentTail, each optional
 *  14  words, tips and gauges (D414): /vendor/chat/tip.js (`data-tip`,
 *      `data-tip-title`, `data-tip-doc`: a tip after the pointer has rested,
 *      or on keyboard focus, in shadow roots and dialogs too; hideTip,
 *      syncTips, tipDocs), /vendor/chat/gauge.js (ring, bar) with
 *      gauge-model.js (share, toneOf, amount, figures; pure) and
 *      gauge-css.js, in chatCssText too; /vendor/chat/model-name.js
 *      (modelName: a model's short name)
 *  15  pictures by reference (D416, D417): a ToolImage's `ref` and `from`
 *      (media-model.js refOf, imagesIn), /vendor/chat/previews.js (copies as
 *      wide as they are drawn: widthFor, copyOf, heldCopy, Copies, lane,
 *      STEPS). ChatCtx.loadImage is always asked with want.w for what a
 *      transcript or a gallery draws, one of STEPS; without it only by the
 *      large view (or a save), with want.signal: given up once the person
 *      went on. An Error of its may say `plate` (no smaller copy: the box
 *      alone) or `again` (worth asking once more). A picture's box is made
 *      before it, from w and h, or one that stays: ChatCtx.imageRead is no
 *      longer called
 *  16  a session on several tiles (D441): a FileChange's `tile`, a change
 *      set's files under their tile (tools.js groupFiles, cards.js filesView,
 *      fileRows, placeView), and ChatCtx's placeOf: the tile a call or a
 *      request is about, beside its headline
 */
export const KIT = 16;
