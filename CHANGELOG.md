# Changelog

## v1.39.1 - 2026-12-29

- Fixed: a place or item the agent suggests no longer sometimes arrives as a
  character. When a new element comes without a kind, the agent is asked for one
  instead of it being filed as a character.
- Changed: linked names now count toward a scene's length, and toward the
  estimated manuscript pages. Works that already have linked names are recounted
  the first time the app starts, so their counts go up a little. Rebuilding the
  appearance index no longer changes a work's length.

## v1.39.0 - 2026-12-29

- Changed: Story World opens as a plain list, so far more of it fits on screen.
  Suggestions and contradictions are under To review; the ledger, continuity
  checks, relationship map and foreshadowing map are under Records.
- Changed: a sheet opens for reading. Press a part to edit it. It also shows
  the settled facts the ledger holds about that character or place.
- Changed: style and illustration style moved from Story World to the scene
  panel's Work tab.
- Changed: a ledger entry shows its text first; press it for its actions.
- Changed: rebuilding the appearance index shows how many scenes and names it
  will link and asks first. It keeps each scene's earlier text in version
  history and skips scenes that changed meanwhile.
- Added: edit aliases on an element's sheet. An alias another element already
  uses is refused, and you are told whose it is. Typing `@` and picking the
  other side of a relationship find elements by alias too.
- Changed: renaming an element keeps the old name as an alias, and lets you pick
  which ledger facts move to the new name.
- Changed: Settings says everything Check & propose switches off, and why
  settlement, independent review and suggestions do not run without it.
- Added: scenes now have a place in story time as well as in reading order. A
  flashback with a story date goes where it happens, and the Story time table
  can show scenes in either order.
- Changed: the agent writes a scene from how things stood just before it in story
  time: each person in it, where and when that was last recorded, what it was
  before, and their age worked out from the date. What the scene itself changes
  is listed apart.
- Changed: settlement also records each scene's day, time of day and main event,
  and why a character's state of mind turned.
- Changed: long element summaries are shortened to fit the agent's brief instead
  of dropping the element.
- Changed: relationships follow story time too. A flashback gets how two people
  stood then, and the relationship map shows the present for an episode that
  ends on a flashback.
- Changed: the agent finds an element by alias when it adds a relationship. When
  two elements share the name, it is told so instead of picking one.
- Changed: the agent is told when an element it creates has a name or alias like
  an existing one, so it can ask you.
- Changed: organizing and Story World's AI button read the suggestions still
  waiting for you and do not add the same ones again.
- Fixed: writing a flashback handed the agent present injuries and whereabouts.
  Rewriting a settled scene handed it how the scene ends.
- Fixed: a fact lost its earlier value in past scenes once a later one replaced it.
- Fixed: rebuilding the appearance index turned AI summaries into ones marked as
  written by hand, which stopped them from updating.
- Added: add a character, place, item or concept straight from the list. A name
  that already exists offers to open its sheet.
- Added: an AI button on an element's sheet and on the Story World list. Ask in
  one line, fill in what the manuscript says, shorten long summaries, or look
  for elements recorded twice. You see each change before and after, apply the
  ones you want, and can undo them. It needs your own AI provider.
- Fixed: leaving a sheet or the style notes with unsaved changes now asks
  first, whichever button you leave by.
- Fixed: deleting a relationship that changed over the story removes its whole
  history at once, after asking.

## v1.38.1 - 2026-12-28

- Added: from a ledger entry or fact card, ask the AI to find sentences
  that conflict with it. Open a finding to jump to the passage. The latest
  review has its own filter so older findings stay available separately.
- Added: undo one change at a time in version history and leave a short
  reason on a version, ledger entry or fact card.
- Added: choose a starting weekday to show weekdays in the story timeline.
- Added: back up to the configured Markdown folder from the library. Local
  folder backups also run after editing pauses and when you quit.
- Changed: story time, settlement and independent review are easier to find.
  On narrow windows the side pane keeps its state while another panel is open.
  The fact card's text search is now labeled as a search for earlier wording.
- Changed: removed an unused D-Bus dependency from the desktop app.
- Upgrade: the library schema is now 69. Update all devices before syncing.
  Keep a pre-upgrade backup to restore if you return to an older version.

- Fixed: a picture the agent added to a scene could show as a line of
  `[[illustration:…]]` text instead of the picture.
- Fixed: an agent's edit that ended at a paragraph break could drop the first
  letter of the next paragraph.
- Fixed: the agent could not read the end of a long scene. It now reads one in
  pages, all the way through.
- Fixed: the agent could replace a whole scene it had read only in part, losing
  the rest. It now has to read the scene to the end first.
- Fixed: a long scene read only in part could be recorded as settled, or as
  reviewed with nothing found. It now waits for another try, or shows as read
  only in part.
- Fixed: when a lookup returned more than the agent can take in at once, the end
  was dropped. The agent can now read on to the end of any lookup, and through
  every fact card instead of the latest 50.
- Changed: when several long scenes are settled or reviewed at once, each group
  that fits is read in full in a pass of its own, so none is judged half read.

## v1.38.0 - 2026-12-27

- Added: several passages from the manuscript, from different scenes too, can go
  to the agent with one message.
- Fixed: a passage quoted for the agent while it was working was left out of the
  queued message.

## v1.37.0 - 2026-12-27

- Changed: Linetta has a new look. Only the manuscript is a sheet of paper; the
  tools around it are a quiet grey, and vermilion marks just the place you are
  writing. Pretendard sets the interface and MaruBuri the manuscript, both
  shipped with the app.
- Changed: the library opens on the last sentence you wrote, with one button to
  go on from there. Works without a cover get one drawn from their title.
- Changed: the row of buttons above the manuscript is now one strip of labelled
  tools at the side, along the bottom on phones.
- Changed: ⌘K (Ctrl+K) finds scenes, records, sentences in the manuscript and
  commands from one box. ⌘P still works.
- Added: picking out words with the mouse offers highlight, note, fact check,
  ask the agent and draw it, right above them.
- Added: the ribbon at the top of the sheet takes you back to where you last
  typed. The bars in the outline show how long each scene is.
- Added: letter size, line spacing, paper and light or dark can be changed from
  the manuscript, with the 가 button.
- Changed: making an illustration uses the whole window, so the form is never
  cut off and its buttons are always in sight. Settings lists its categories at
  the side.
- Fixed: text sizes that varied from screen to screen, and panels cut off in
  small windows.

## v1.36.0 - 2026-12-27

- Changed: Linetta now updates itself in the background. It looks for a new
  version at launch and every few hours, downloads it while you write, and
  applies it when you quit. Installs from an MSI, `.deb` or `.rpm`, which need
  administrator rights, still wait until you ask.
- Added: a card in the corner shows how far the download is, then offers
  "Restart". Restarting saves your text first, shows that the new version is
  being applied, and reopens the screen you were on. The system dialogs that
  used to ask are gone.
- Added: Settings → General → Updates shows your version, checks on demand, and
  turns automatic updates off.
- Fixed: a copy started hidden at login came back hidden after an update.

## v1.35.0 - 2026-12-27

- Added: a copy button under each of your messages and each reply in the agent
  panel. A reply is copied as the markdown the agent wrote, so its headings and
  lists survive when you paste it to another agent.
- Added: a list of your conversations with the agent. "History" in the agent
  panel shows each one's first message, date and first reply. Open one to read
  it and go on from there, or delete it. Conversations from before this version
  are kept together as one, because only the last place you started over was
  recorded.
- Changed: "New conversation" now opens an empty log. The one you were in moves
  to the list; before, it stayed on screen above a line.
- Fixed: a long conversation showed only its newest 100 entries, tool calls
  included, when the panel was reopened. It now shows 300, with a button for
  earlier ones.

## v1.34.1 - 2026-12-26

- Changed: the passes that run after a turn (settling the ledger, the episode
  review, the impact check and organizing suggestions) now start with the scenes
  and records they always read, and the agent is asked to make independent
  lookups together. Both mean fewer requests for the same work, so less of your
  limit or bill.
- Changed: when the agent tried to write before reading the story brief, it was
  only told to read it, and could be stopped again for a missing plan. It now
  gets the brief and hears about the plan in one answer, so it does not send the
  whole scene an extra time.
- Changed: on the Anthropic API, the scenes those passes start with are now
  cached from the first request.
- Fixed: an edit made in ZEN mode that kept the text the same length, such as
  one letter for another, was missing after leaving ZEN, and typing on saved the
  old text over it.
- Fixed: leaving ZEN mode went back to where you had entered it, with the cursor
  off screen, and entering it while reading went to the top of the scene. The
  lines on screen now stay the same both ways.

## v1.34.0 - 2026-12-26

- Added: reading mode. "Read" on the top bar, or Cmd/Ctrl+Shift+E, locks the
  text so a stray key cannot change it, and the same button or key goes back to
  editing where you were reading. It stays on as you move between episodes, and
  works in ZEN mode.
- Added: highlights, and notes that belong to a passage. In reading mode, select
  some words and choose Highlight or Note; while editing, both are on the
  right-click menu, and Cmd/Ctrl+Shift+M adds a note to the selection or the
  sentence at the cursor. The side pane's new Notes tab lists every one in the
  work, opens its passage, and ticks off the ones you are done with. An agent
  reads your open notes with the passage they are about. It does not see
  highlights or finished notes.
- Fixed: when an agent rewrote a scene, its margin notes could no longer be
  opened or deleted, although the agent kept being told them. Notes are now kept
  outside the text and find their passage by its words. A note whose passage was
  rewritten stays in the Notes tab.
- Fixed: opening another scene, or an agent changing the open one, threw the
  editor to the end of the text. Each scene now opens where you left it, with
  the cursor and the lines on screen where they were, also after a restart. A
  scene you have not opened on this device yet starts at its top. Closing a side
  panel no longer moves the page either.
- Changed: manuscript paragraphs are now set flush on both edges, like a printed
  novel, in the editor, ZEN mode and the reference pane. The right edge used to
  be ragged. To keep the spacing even, a Korean line may now break inside a word.
- Note: this version updates your library, and v1.33.0 or earlier cannot open it
  afterwards. If you sync, update Linetta on every device.

## v1.33.0 - 2026-12-25

- Added: on Claude Code, Antigravity and ChatGPT (Codex), the agent panel shows
  what is left of your subscription's 5-hour and weekly limits. Settings → Agent
  has the details: when each limit resets, limits for single models, and how
  many tokens Linetta's agent used in that time. The services report a share of
  your whole account, not a number of tokens, and Codex only reports it with a
  reply.
- Changed: when the agent looks things up in the story ledger it gets shorter
  results, with entries about the name it asked for first. Facts a later one
  replaced are left out and counted, and it can ask for them.
- Fixed: in a work with many characters or open continuity notes, a list could
  be too long for the agent to receive whole, and it lost the end:
  relationships, storylines or the last notes. Those lists now come in pages.
- Fixed: the token count under an agent reply left out what went through the
  service's cache, so a Claude turn that sent a hundred thousand tokens could
  read "Input 12".
- Fixed: a Hangul (HWPX) export put every paragraph in Hangul's default style,
  although v1.26.0 said it used named styles. Body, headings, quotes, scene
  breaks, lists, captions, the title page and the contents now each have their
  own ("리네타 본문", "리네타 제목 1"…), so changing one in Hangul restyles
  every paragraph of that kind. The manuscript looks the same as before.
- Fixed: when settling earlier scenes into the story ledger ran out of time, the
  agent started the same work over after every turn that wrote prose, and each
  try used up tokens. It now waits longer between tries, from 30 minutes up to
  7 days, and takes one scene at a time. Changing the scene starts the count
  over.
- Fixed: tokens used by a Claude Code or Antigravity reply that failed or timed
  out were missing from the usage in Settings. The numbers there may look higher
  than before.
- Changed: ChatGPT (Codex) and OpenAI requests now help the service reuse its
  cache within a work, which can lower what a long turn uses.
- Fixed: the usage list in Settings showed suggestions for episodes you write as
  "organize" instead of by name.
- Note: this version updates your library, and v1.32.0 or earlier cannot open it
  afterwards. If you sync, update Linetta on every device: one still on an
  earlier version cannot take in works sent from this one.

## v1.32.0 - 2026-12-24

- Fixed: on Windows, choosing Antigravity opened an empty terminal window, and so
  did each of its replies. Codex replies, updating Claude Code from Settings and
  web search through Aside had the same problem.
- Added: you can attach images to an agent message on the Claude Code provider.
  It used to refuse them. Antigravity still takes text only.
- Fixed: the independent episode review often failed with "timed out" within a
  minute. It had not timed out: it had used all its tool calls looking things
  up and was stopped before it could report. It may now look up twice as much,
  and reporting no longer counts against that. If it does run out, the status
  line says so instead of blaming the time.
- Fixed: on Claude Code, an agent tool that took over a minute was cut off and
  its result lost, although the tool went on running. This hit reviews of
  several scenes and publishing while it waited for your approval.
- Fixed: model lists were missing the newest models. ChatGPT (Codex) now lists
  GPT-6.2 and GPT-6.3, and Claude Code lists Opus 5.6, Sonnet 5.6 and Fable
  5.2. Both also pick up later models without waiting for a Linetta update in
  most cases. If you left the Codex model on the provider default, it follows
  the first model your account lists, which is now a newer one.
- Fixed: Settings → AI models loads the model list by itself when you choose a
  provider. It used to stay empty until you pressed Refresh, and the field
  suggested names you had typed for other providers instead.
- Fixed: when the `agy` CLI lists no Google models, Linetta says so and suggests
  updating it instead of showing an empty Antigravity model list.
- Changed: when an agent makes several episodes private on Linetta Works, or
  public again, you are asked once with the whole list instead of once per
  episode. Episodes already in that state are left out.

## v1.31.1 - 2026-12-23

- Changed: when an agent publishes several episodes to Linetta Works, you are
  asked once instead of once per episode. The dialog lists every episode that
  would go up and marks the ones whose text would be replaced. They go up in
  outline order; if one fails, the ones after it are not sent and the agent
  is told which are left.
- Changed: the engine now calls itself Linetta, not TARS, in the prompts it
  gives Claude Code, Codex and Antigravity and in its prompt cache keys. The
  first agent turns after this update may miss the provider's prompt cache
  once.
- Fixed: the engine's debug log no longer contains the text sent to a model or
  its answers, which could include your manuscript. It keeps only the
  provider, the status and the length.
- Fixed: when a provider fails to summarize a scene, the engine no longer
  prints the provider's error text, which could quote the scene. The reason is
  still in the activity log.
- Fixed: an agent turn on Antigravity no longer stops without a reply when the
  model reaches for a shell or another tool Linetta refuses. The model is told
  why it was refused and carries on with the request.
- Fixed: the library no longer lists works that exist only on another device
  under "new versions in Linetta Works", where opening one failed with
  "project not found". On a phone, the sync banner in the workspace no longer
  squeezes into a narrow column.

## v1.31.0 - 2026-12-19

- Added: a side pane next to the manuscript. Open another scene there to
  read while you write; it stays put while you move around the outline, and
  it is read-only, so you always know where you are typing. Open it from the
  toolbar, or with "Open beside" in a scene's outline menu. Drag its edge to
  resize it, double-click for half and half.
- Added: see what the agent changed. When a reply edits a scene, a button
  under it opens the scene's text from before that reply next to the text
  now, paragraph by paragraph with the changed words marked. Step through
  the changes, jump to any of them in the manuscript, or go back to the old
  version.
- Changed: version history moved into the same side pane, as "Changes". It
  always compares a version with the manuscript as it is now, opens on the
  newest one that differs, and is in each scene's outline menu. Versions say
  why they were kept: new ones from before an AI edit, a restore or a batch
  replace are no longer listed as manual saves.
- Fixed: a scene's text is kept as a version when you first edit it after
  opening it. Before, an autosave version needed two idle minutes in the same
  scene, so most sessions left none.
- Fixed: restoring a version could lose what you had typed in the last
  moment, and could switch the editor to another scene if you had moved on.
- Added: you can keep talking while the agent works. Send a message while
  it is thinking or using tools and it waits above the composer, then
  reaches the agent at its next step, so it can change course without
  being stopped. A message sent while the agent writes its final answer
  makes it answer again. With Claude Code or Antigravity, which run their
  own tools, the message goes out as the next turn when this one ends. If
  you stop the turn or it fails, waiting messages return to the composer.
- Added: drag the edge of the outline or the right panel to change its
  width. The app remembers it, separately for scene details and for the
  agent and the other wide panels. Double-click the edge for the default
  width; the arrow keys work too.
- Changed: the agent's replies are easier to read. They use the app's sans
  font, with color on headings, list markers, quotes and tables, and a wide
  table scrolls on its own. The agent is also told to answer first, keep it
  short without dropping failures or open decisions, and use tables, lists
  and emoji where they help.
- Changed: the scene details panel is split into two tabs. "This scene"
  has the count, your direction, the plan, who appears and the plot; "Work"
  has the overview, synopsis, writing record and length settings, which stay
  closed until you need them. Plans, overviews and synopses read as
  formatted text with long paragraphs broken up, and a click edits them;
  what you wrote is not changed. Save buttons in Writer's Direction appear
  only when there is something to save.
- Changed: the engine no longer depends on TARS, which was archived. The
  model-provider layer, the web fetch and search tools and the reader for old
  memory logs it took from TARS v0.77.1 now live in the engine itself; nothing
  changes for writers, and saved Codex sign-ins keep working.
- Fixed: a range such as "5~9화와 12~13화" in an agent reply was struck
  through.
- Fixed: HTML in an agent reply, such as a line break inside a table cell
  or a fold-out section, showed as raw tags. It is now rendered, with
  scripts, styles and remote images removed.

## v1.30.0 - 2026-12-17

- Added: the style check says what it covered. One line next to its
  findings tells you which built-in patterns ran, whether you have rules of
  your own, and that no one has read the scene for context, so zero
  findings no longer reads as a pass. It also measures dialogue rhythm: how
  many lines of dialogue there are, how long they run, and where four or
  more come in a row.
- Added: the style reference scene does more. The agent sees an excerpt of
  it when it plans a scene, the Style section says whether the reference
  changed since you chose it, and the check suggests a look when a scene's
  dialogue runs much shorter and denser than the reference's.
- Added: independent review also reads scenes the agent only revised, and
  keeps each result with the scene version it read. Under the agent's
  answer, a line per scene says whether the review is waiting, done,
  failed (and why), out of date or did not run. Ask the agent to review as
  well and it waits for the review before answering. When you ask for
  fixes, it changes only the flagged spans, after a checkpoint, and
  reviews the new text again.
- Added: correction examples. The agent can propose a before/after example
  of your style; the ones you approve in the Style section go into the
  brief for new scenes, at most three, nearest first. "Use approved
  correction examples when writing" and "Let the agent fix flagged spans"
  in Settings turn these off.
- Fixed: on a computer set to Korean or Japanese, Git sync treated a new,
  empty remote as a failed pull.

## v1.29.0 - 2026-12-12

- Added: Antigravity as an AI provider. It runs Google's `agy` CLI you
  already have installed under your own Google sign-in, with no API key, and
  lists only Google's Gemini models. Like Claude Code, it can use only
  Linetta's tools: Linetta refuses every request from Antigravity's own file,
  shell and web tools, and runs it with settings of its own rather than yours
  or your other MCP servers. Homebrew and direct-download builds only, not
  the Mac App Store build or mobile.
- Security: the engine is built with Go 1.27.5 (GO-2026-7049,
  GO-2026-7038); React Router is 7.18.7, and the Rust `cookie` and
  `serde_json` crates are 0.18.4 and 1.0.157 (RUSTSEC-2026-0594,
  RUSTSEC-2026-0649, RUSTSEC-2026-0650, RUSTSEC-2026-0659).

## v1.28.0 - 2026-11-22

- Added: the agent can take back what it put on Linetta Works. Ask it to
  make a published episode private, or the whole work private, and it can
  make either public again later; it can also take the cover down. As with
  publishing, nothing changes until you approve it in the app, and the
  approval window says the change can be undone. Deleting a work is still
  done on the Linetta Works site.
- Security: updated the `url` Rust crate to 2.5.9 for RUSTSEC-2026-0592.

## v1.27.0 - 2026-11-21

- Added: web search for the agent on a Mac with the Aside browser
  installed. The agent can look up real-world facts (places, periods, jobs,
  how things work) and say where it found them; it reads Google, Naver or
  DuckDuckGo results in a background tab of your own browser, with no
  search key. It works with every provider, Claude Code included, while
  Claude Code's own web tools stay off. Only the question goes out: the
  agent is told never to put the manuscript's sentences, plot or invented
  names into a search. Not in the trial, the App Store build or on mobile.
- Fixed: with Claude Code installed more than once (an npm install in
  ~/.local and a Homebrew one, say), Linetta could keep using the older one
  after you updated, and a newer model failed with a message telling you
  to check your internet connection. Linetta now uses the newest install it
  finds, says when Claude Code is too old for the model, and offers an
  "Update Claude Code" button there and in Settings, which needs no restart.

## v1.26.0 - 2026-11-16

- Added: ask mode in the agent panel. Switch between Write and Ask; in Ask,
  the agent answers from the manuscript only, changes nothing, and puts the
  sources it relied on under the answer as cards. The engine checks every
  quote against the scene first. Clicking a card or an [n] in the answer
  opens the scene at that paragraph. If the manuscript has no answer, the
  agent says so instead of guessing. Ask turns run no reviews afterwards.
- Added: export to Word (DOCX), Hangul (HWPX) and plain text (TXT), for the
  whole work, a part, an episode or a scene, from one export window that
  also keeps Markdown. DOCX and HWPX take font, size, line spacing,
  first-line indent and a new page per episode, and use named styles so the
  whole manuscript can be restyled at once. They can also include the
  illustrations themselves (PNG, JPEG, GIF), a title page and a table of
  contents. Pictures that cannot go in are left as "[Illustration: caption]"
  and the save message says how many.
- Added: the foreshadowing map. Promises, running gags and reader questions
  from the story ledger are drawn on an episode axis: where each was
  planted, when it is due, when it paid off. Overdue items stand out, and
  you can filter by kind, status and part.
- Added: relationships that change over time ("colleagues until episode 12,
  enemies from 30"). The entity sheet shows each relationship's history,
  and with a scene open, "Change" records a change from that scene on. The
  agent records changes the same way, through the proposal box.
- Added: the relationship graph, from the story world panel or the command
  palette. Move the episode slider to see the relationships as of that
  episode, with the ones that began or changed there highlighted. Click a
  line to see its history and the quote behind it, a node to open its sheet.
- Added: the proposal box takes story ledger items (new promises, gags,
  questions, decisions, or marking one paid off) and relationship changes.
  Names you turn down are remembered per work and not proposed again by a
  tidy-up; the list under the proposal box lets you allow them again. A
  proposed name that partly matches an existing one ("Minjun" and
  "Kang Minjun") is marked as similar.
- Added: tidy-up suggestions. "Suggest updates from this episode" in the
  command palette reads the episode's changed scenes and puts new
  characters, places, relationships and ledger items into the proposal box,
  each with a quoted paragraph; nothing changes until you accept. Under
  Settings → Agent → "Suggest updates from episodes you write" you can let
  it run on its own when you move to another episode or after 10 minutes
  without typing. It is off by default, sends the manuscript to your
  provider (which costs tokens) and does not run on the trial.
- Added: search by meaning, on this device. Turn it on in Settings → Writing
  → Search by meaning, or from the search window: Linetta downloads a search
  model once (about 129MB) and indexes your paragraphs in the background.
  The search window (Cmd+F) then has a Words | Meaning switch, and a
  meaning result opens the scene at the matching paragraph. It is off by
  default, and the manuscript never leaves your device. The agent's
  manuscript search also uses it when it is on. Turning it off can delete
  the model and the index.
- Changed: the engine is built with Go 1.27, and is about 18MB larger
  because it carries the search runtime.

## v1.25.0 - 2026-11-15

- Added: the Linetta trial. With no provider set up, the agent panel offers
  "Try it without a key": connect this device to your Linetta Works account,
  agree to the trial's notice, and the agent runs on a fixed number of
  tokens, once per account. Requests go through Linetta Works to Anthropic's
  Claude Haiku model; Linetta Works keeps no text, only the tokens used. The
  panel shows what is left, and when it runs out, how to connect your own
  key. The trial is also the first row under Settings → AI provider. A trial
  turn uses a smaller tool set and runs no background passes.
- Added: while the model writes out a tool call, the agent panel names the
  tool it is preparing ("Preparing: Continuity check…") instead of
  "Thinking…". Anthropic, OpenAI-compatible and ChatGPT sign-in providers
  report it; Gemini and the Claude Code CLI still show "Thinking…".
- Added: manuscript search, in the app and the agent's search tool, now
  points to the paragraphs inside a scene that match, numbered the same way
  as the continuity check's citations. An existing library is indexed on the
  first launch after updating.
- Added: clicking a continuity check's ¶ citation opens the scene at that
  paragraph and highlights the quoted sentence. If the text has changed since,
  it highlights the paragraph, or says the paragraph is gone.
- Fixed: "Copy this episode text" in the web novel preset did nothing,
  because the window was not allowed to call it.
- Fixed: the episode review's description said it does not run on the Claude
  Code provider. It does, as one more claude call that counts toward your
  Claude plan.

## v1.24.0 - 2026-11-14

- Added: a thinking depth for the built-in agent under Settings → Agent
  (model default, low, medium, high). A lower depth answers sooner and costs
  less; it applies to the turn and its background passes.
- Added: a background pass model per provider under Settings → AI models. The
  self-review, settlement, episode review and impact review run on it, so a
  lighter model can take them while the turn keeps the one you chose. Left
  empty, the passes use the turn's model; a pass model that cannot be reached
  falls back to it.
- Added: agent usage under Settings → Agent. Every request the agent sends,
  the turn's and each background pass's, is recorded on this device with its
  input, output and cache tokens. The section shows the last 30 days by kind
  and model, with the cache hit rate. Records older than 90 days are removed.

## v1.23.0 - 2026-11-14

- Added: a writer's default style under Settings → Writing. Its phrases to
  avoid and sentence limit join every work's style check, and each violation
  says whether it broke your default style or the work's own rule. Where both
  set a sentence limit, the work's wins; a work can also say it has none. The
  old "phrases to avoid in every work" setting moves into it once.
- Added: prose notes for your default style. Every brief and the inline
  editor carry them as your direction, ahead of the work's own style notes,
  which win where the two disagree.
- Added: a work can turn your default style off in its style section; the
  switch travels with the work when it is restored or synced.
- Added: an agent can propose your default style from your manuscripts
  (`linetta_propose_style_profile` with `scope: "writer"`). It waits under
  Settings → Writing until you approve, edit or discard it. A client pinned to
  one work cannot propose it.
- Changed: the writer profile's help no longer asks for style preferences;
  style goes in the default style, where it reaches agents as your direction
  rather than as a memo.
- Added: AI summaries, off by default (Settings → AI models). With them on, the
  provider you connected for the built-in agent writes the summaries of long
  scenes and can rewrite the work's synopsis on request; a summary you wrote
  yourself is never replaced.
- Added: an episode can have a minimum and maximum length beside its target.
  The outline gauge shows how far an episode falls short or runs over. New
  web-novel works start at a 5,000-character minimum (with spaces) and a
  5,300 target; an existing web-novel work without a range offers once to
  take it, for that work or for all of them.
- Added: length presets for web-novel works set the counting basis and the
  episode target together. Save the current settings as your own preset.
- Added: the agent keeps to the episode length. Its brief carries the range
  and how much the current episode still needs, and `linetta_write_scene`
  warns when the last scene leaves an episode short or any scene takes it over
  the maximum.
- Added: submission rules per work (minimum episodes, minimum and maximum
  length, synopsis required) with a checklist in the right panel; click a
  short episode to open it. The Works publish dialog says when the episode is
  under the minimum or over the maximum.
- Added: short stories and novels show an approximate count of 200-character
  manuscript pages.
- Added: the built-in agent writes a plan before prose into an empty episode
  that has none. With settlement on, the first prose write of a turn first
  settles up to three earlier episodes still waiting. External clients get the
  same two facts as warnings from `linetta_write_scene` and
  `linetta_revise_scene`.
- Added: secrets and what characters know. A question in the ledger can hold
  its answer, hidden until you open it, and an open question can be pinned. A
  "who knows what" table shows, for any episode, which secrets the reader and
  each character know. The agent's brief carries them, and settlement reports
  a secret told too early or a character acting on what they cannot know.
- Added: story time. Ledger facts can record time elapsed since an event and a
  character's age, and Linetta reports elapsed time that runs backwards, does
  not fit the in-story dates, or is written twice very differently in one
  episode. A story-time table sits under the ledger. Mark an episode as a
  flashback from the outline so its facts are not compared in story order.
- Added: Linetta Works sync carries the agent's conversations, and the iOS app
  syncs with Linetta Works like the desktop app. The Mac App Store build still
  leaves sync out.
- Added: the library shows the Linetta Works gallery; a work opens its page in
  your browser.
- Added: the agent panel's starters are MCP prompts, so Claude Code and other
  clients run the same ones (for example `/linetta:draft_current_scene`).
- Changed: when an agent, built-in or external, publishes to Linetta Works,
  the app asks you first and shows what will be sent. Nothing goes out if you
  decline or do not answer within two minutes.
- Fixed: the phrases to avoid and the episode review, settlement and impact
  review switches were lost when the app restarted.
- Fixed: the work's total character count in the right panel changed only
  after reopening the work.
- Fixed: rebuilding the mention index sent settled episodes back to waiting
  for settlement.
- Fixed: a work restored as a new copy kept mentions and note markers pointing
  at the original work's characters and notes.
- Security: the engine is built with Go 1.27.4 (GO-2026-6859).

## v1.22.0 - 2026-11-05

- Added: the iOS app has the built-in agent. It connects with an API key
  (Anthropic, Google Gemini or an OpenAI-compatible endpoint) kept in the iOS
  Keychain. A turn in progress may stop when the app goes to the background.
- Added: the iOS app and the Mac App Store app can connect a Linetta Works
  account and publish episodes, sheets and the cover. Linetta Works sync stays
  out of the App Store builds.
- Added: choose per work whether characters are counted with or without
  spaces. The editor, outline, episode progress, publish dialog and the
  agent's brief all follow it; existing works keep counting with spaces.
- Fixed (iOS): an empty scene showed no cursor or hint, so it was hard to find
  where to type; tapping the empty area below a scene now goes into the text.
- Fixed (iOS): ZEN mode had no way back on a touch screen. It now has an Exit
  button below the status bar.
- Fixed (iOS): the first-run tour card and the outline's "…" menu were cut off
  at the screen edge.
- Changed (iOS): folder sync, the open-folder menu items and the MCP button,
  none of which can work on iOS, are no longer shown.
- Fixed: a message sent right as the agent finished a turn could be refused
  as "this work already has a turn running" while a review started.

## v1.21.0 - 2026-11-04

- Fixed: on a long work, the brief the built-in agent reads could run past what
  one tool result holds, so the world elements, plot, relationships and fact
  notes at its end were cut off, and no settled ledger entry reached it at all.
  The brief now fits, keeps settled entries beside what the story still owes,
  and names any section it had to leave out.
- Changed: the agent reads the ledger, the world elements and the outline in
  pages, so a long list is no longer cut short. Ledger entries come newest
  first.
- Added: pin a settled ledger entry to make it a rule of the work. Pinned
  entries reach every episode's brief, and the agent cannot change or delete
  them.
- Added: start the agent's conversation over without deleting it. The panel
  and conversation search keep everything before it.
- Added: a ledger fact can name its subject, what about it is fixed, and the
  episodes it holds for. The brief shows the state at the episode being
  written, and recording a different value reports the conflict instead of
  quietly saving over it.
- Fixed: "Review finished episodes independently" did nothing with the Claude
  Code provider.
- Added: two optional passes after a turn: settling what a finished episode
  changed into the ledger, and finding the earlier episodes a changed decision
  no longer agrees with. Both are off by default and send manuscript text to
  your provider again.
- Added: a promise in the ledger can reach an arc, a volume or the whole work,
  and drops out of the brief past its reach unless it is due. A work split into
  volumes and arcs shows the current arc in the brief.
- Added: Sample check in continuity compares episodes two at a time, with no
  conversation behind it, and records only contradictions.
- Added: duplicate a work to try a large change on, and rebuild the appearance
  index for episodes written before their names were registered.
- Changed: editing a published episode now says readers keep the old text until
  it is published again, and publishing shows any open high-severity findings.
- Security: the updater no longer pulls in a zip library with a known flaw
  (RUSTSEC-2026-0429).

## v1.20.3 - 2026-11-01

- Changed: Settings is now eight tabs across the top instead of a sidebar with
  thirteen entries, with one set of text sizes and controls throughout.
- Fixed: on Windows, Git Sync opened a terminal window for every git command.
  It now runs without one.
- Changed: on Windows, Git Sync can no longer answer an SSH prompt, so it fails
  with the reason instead of waiting. If it reports
  `Host key verification failed.` or `Permission denied (publickey)`, run `ssh`
  once in a terminal to accept the host key, or add your key to ssh-agent. The
  `ssh_askpass` line above that reason can be ignored.

## v1.20.2 - 2026-11-01

- Changed: the Mac App Store build no longer includes Linetta Works. Publishing,
  Linetta Works sync, automatic sync and the encrypted folder mirror are gone
  from it, so it sends nothing to a server the developer runs. Folder Sync stays
  as a Markdown export. Other builds are unchanged.
- Fixed: the iPhone and iPad app showed Tauri's default icon instead of
  Linetta's.

## v1.20.1 - 2026-11-01

- Fixed: a work pulled from another device would not open and showed
  `project has no opened node`. Works already pulled are repaired when the app
  starts, and open at their first scene. Nothing was lost.
- Fixed: updating on Windows could stop with "Error opening file for writing"
  while an MCP client kept `linetta-mcp.exe` running. The installer now closes
  it first, so MCP clients need to reconnect after the update.
- Fixed: on Windows, the Claude Code provider opened a terminal window every
  time the agent called it. It now runs without one.
- Fixed: when the Claude Code login had expired, the connection test said to
  check your internet connection. It now says to run `claude auth login` in a
  terminal.

## v1.20.0 - 2026-11-01

- **Automatic sync.** Turn it on once and your works move between devices by
  themselves: changes go up a few minutes after you stop editing, and changes
  from another device come in while the app is open. It is off until you turn
  it on, and it shows how many works and how much data will move first. It only
  brings in a work you have not changed. If two devices edit the same work, a
  conflict screen keeps both manuscripts and lets you choose. If sync stops, the
  Sync settings and your gallery say why.
- **Choose what syncs.** Images, version history, work skills and memory, global
  skills and your writer profile can each be turned off, with their current size
  shown. The choice follows your account to every device. Anything you turn off
  stops uploading and is left alone on your other devices.
- **Global skills and your writer profile move too.** They travel with your
  library, so a new device gets them from your connection and recovery key.
  Agent conversations, usage history, provider settings and API keys stay on
  each device.
- **One sync, three destinations.** GitHub and folder sync now carry the same
  items as Linetta Works, encrypted under `.linetta/`, and your readable Markdown
  export continues beside it. Pick one primary destination; the others are
  upload-only mirrors you can restore from. On Mac App Store builds, folders can
  only be mirrors.
- **Deleting a synced work is gentle on other devices.** The work moves to the
  Archive there instead of disappearing, and the manuscript stays.
- Linetta Works sync requires agreeing to the updated terms on the site before
  uploading again. Downloading keeps working in the meantime.
- Update every device before uploading from this version: v1.18 and earlier
  cannot read what it uploads.

## v1.19.0 - 2026-11-01

- **The agent can look back.** When a long conversation no longer fits in what
  the agent reads, it can now search the part that was cut and read it around a
  match, instead of guessing or asking you again. The tools are
  `linetta_search_history` and `linetta_read_history`, for the built-in agent
  only; MCP clients cannot see them.
- **Work notes can shed finished decisions.** When its working notes fill up,
  the agent can move a line to an archive instead of deleting it. The agent can
  find archived lines by searching, and you can read, restore or delete them
  under Archived notes in the Memory settings. Older saved experiences move to
  this archive once, when the app starts.
- **Longer conversations on Claude Code.** The agent now keeps about 100,000
  characters of conversation on the Claude Code provider, up from 40,000. Other
  providers stay at 40,000. Conversation memory in Settings overrides this for
  any provider, from 20,000 to 200,000; leave it blank for automatic.
- **App search reads your prose.** Search across the app now looks through the
  text of your scenes rather than the file format around them, so a word no
  longer matches something that only appears in the formatting. Scenes brought
  back by restoring an outline can be found again.
- **Private Vault is now Linetta Works.** It has moved to the top of the Sync
  settings, above GitHub and folder sync. Nothing about how it works changes.
- Fixed: a name followed by a Korean or Japanese particle, such as `곰배는`, is
  now found when the name is a mention in your text, and search previews no
  longer break around it.

## v1.18.0 - 2026-10-31

- **The agent asks with a card.** When it needs several decisions from you, the
  agent now shows one card with up to six questions instead of listing options
  in its reply. Pick an option or type your own for each question, then send
  all the answers at once. An open card survives an app restart. The tool is
  `linetta_ask_writer`, for the built-in agent only.
- **The agent can tidy the whole Story World.** Tell it to, and it can edit and
  delete elements, relationships, fact cards and threads through
  `linetta_apply_story_ops`, and remove aliases and attributes. Deletions can
  be undone from the agent panel until you restart the app, for the last eight
  changes.
- **The agent can clear continuity checks.** `linetta_list_continuity` reads
  the observations and `linetta_update_continuity` ignores, resolves, reopens
  or deletes them, one at a time or for a whole check. Both are in the Review
  group.
- **Delete from the screen.** An element's sheet and each continuity
  observation now have a delete button. These deletions cannot be undone.
- **Private vault on the work screen.** In the invited beta, open the vault
  from a work to upload it, get the latest version, settle a conflict or go
  back to a restore point. The library and the work screen show when a newer
  version is waiting; nothing downloads on its own. Settings can fetch a work
  that is not on this device yet, and delete a work from the server without
  touching the copy on this device.
- Fixed: bold text that ends in punctuation before a Korean or Japanese
  particle, such as `**이름(별칭)**이고`, now shows as bold instead of leaving
  the asterisks visible.

## v1.17.1 - 2026-10-31

- **The agent can accept and reject suggestions for you.** Tell it to accept a
  batch or reject the rest, and it works through the suggestions inbox and
  reports what was applied, linked and failed. It acts only when you tell it
  to. The new tools are `linetta_list_proposals`, `linetta_accept_proposals`
  and `linetta_reject_proposals`, in the Check & propose group.
- Fixed: accepting a suggestion whose name is already in the work no longer
  fails with a database error. A candidate with the same name and kind links to
  the existing record, adds only what that record lacks, and takes its
  relationships with it. The same name on a different kind of element is
  refused until you rename it.
- Fixed: a failed suggestion can now be rejected. It used to stay in the inbox
  for good. Selecting a relationship also selects the failed character it needs,
  so a retry no longer fails on the dependency.
- Fixed: a relationship listed before its character no longer fails when both
  are accepted together.
- Fixed: "같은 대상일 수 있음" now also appears for a name that reached Story World
  after the suggestion was made.

## v1.17.0 - 2026-10-31

- **A ledger that holds a long work together.** The work's Canon panel now
  keeps promises, running gags, open questions, decisions, numbers, the
  timeline, who knows what and planned cuts, each marked open, paid or dropped.
  Paying one off asks for the line that does it. Each part can have its own
  role, goal and tension. The agent sees what is still open while it writes,
  and can read and edit the ledger with `linetta_list_ledger`,
  `linetta_edit_ledger` and `linetta_set_part_arc`.
- **Scene plans stay apart from summaries.** A scene now has a plan of its own
  beside its summary, and the story brief shows it as the plan for the current
  scene. Plans kept in the summaries of empty scenes move across when you
  update.
- **A second reader for each episode.** Turn on the independent episode review
  in Settings and a separate read-only pass checks the last three scenes the
  agent wrote. It is off by default. The agent panel also offers review of this
  episode and a critique of the whole part as one-tap follow-ups.
- **Style checks that know long-form habits.** Pick a scene as the reference
  for a work's style. The style check now also finds "not this, but that"
  parallels, sentences that explain instead of showing, sentences repeated
  across episodes and episodes that all end the same way. You can list phrases
  to avoid in Settings.
- **Private vault, in invited beta.** Encrypt a work on this device, keep it on
  Linetta Works and pick it up on another device. It is free for accounts the
  operator admits, needs a recovery key that only you hold, and sends nothing
  until you turn it on. Find it in Settings.
- Fixed: the story brief no longer swells on long works. A character's recent
  appearances stay short, the same episode summary is not repeated for each
  character, summaries of nearby episodes and earlier parts stay in, and the
  style notes come near the top. On one 8-episode work the brief went from
  40,096 characters to 13,253.
- Fixed: replacing text in the manuscript now works across registered names and
  paragraph breaks, keeps a link when only the name changes, and no longer
  trims spaces.
- Fixed: agent story operations now keep the parent you ask for when creating or
  moving a scene, keep summaries given at creation, and keep the title in step
  with a rename.

## v1.16.1 - 2026-10-31

- **The agent says when a conversation has outgrown it.** A long conversation
  has always sent only its most recent part to the model. Now a line in the
  panel marks where that part begins, or says so as soon as the turn starts
  if the panel is open. The agent is told too, so it asks about what it can no
  longer see rather than guessing.
- Fixed: tool results no longer pile up without limit in a long turn. Older
  ones are cleared from what the model sees, and the agent reads them again if
  it still needs them. Your conversation and manuscript are not touched.
- Fixed: searching the manuscript with a word of one or two characters, such
  as most Korean names, now finds scenes with every word, whole phrase first,
  then by how often the words appear. Those words used to be dropped from the
  search, and the agent was handed each matching scene in full rather than a
  short excerpt.
- Fixed: related scenes in the story brief now come only from earlier in the
  work, and a scene that shares a rarer character or item comes before one
  that shares only the leads.

## v1.16.0 - 2026-10-30

- **Put a cover up from the gallery.** Open a picture in the gallery and use
  it as the Linetta Works cover straight away, once this device is connected
  and the work is on the site. The picture chosen as the cover wears a badge,
  and the site's cover shows its review state there. Unlike **Upload sheets
  and cover** in the publish dialog, this sends no sheets.
- **Agents can publish the cover.** Ask an agent and it makes a gallery
  picture the cover with `linetta_publish_cover`, without sending any sheets.
  If the picture is refused or the upload fails, the site's cover and your
  choice stay as they were. `linetta_publish_status` now shows the site's
  cover and its review state.
- Fixed: the consent text in Settings now says that earlier illustrations,
  attached images and character reference images are sent too.

## v1.15.0 - 2026-10-30

- **Illustrations keep the same faces.** A new illustration is sent with up
  to two earlier pictures from the work's gallery, after the characters'
  reference images: pictures of the same characters first, then ones you put
  in a scene or chose to represent one, then the newest. The illustration
  dialog and the agent's request card show them as thumbnails; click one to
  leave it out. When they go along, one paragraph asking the image model to
  match faces and style without copying the composition is added to the end
  of the prompt.
- **Attach images to an agent message.** Attach up to four images (5 MB
  each) with the button beside the message box, by pasting, or by dropping
  them on it. Large photos are scaled down before sending. The images go to
  the model with that message only; the conversation history notes how many
  there were. The Claude Code provider takes text only and says so.
- **Reference images on character sheets.** The character visual sheet has
  its own reference image area: pick several images at once, drop them in,
  or take one from the work's gallery, such as the face an episode 1
  illustration got right.
- **The agent can do the same.** It can choose which earlier pictures an
  illustration request sends (or leave the choice to the app), and save an
  image you attached, or a gallery picture, as a character's reference image.

## v1.14.0 - 2026-10-30

- **Share a published episode.** Once an episode is public on Linetta Works,
  the publish dialog shows Share buttons under its address. X, Threads and
  Naver Blog open their share page in your browser with the episode's title
  and link filled in. KakaoTalk and Instagram have no share page a desktop
  app can open, so those buttons copy the title and link for you to paste.
  Private, rejected and in-review episodes show no Share buttons.

## v1.13.1 - 2026-10-30

- Fixed: in the installed app, illustrations showed only their caption, both
  in the gallery and in the manuscript. They now show the picture again. The
  pictures themselves were never lost.

## v1.13.0 - 2026-10-26

- **Publish character sheets and a cover to Linetta Works.** Each sheet in
  Story World has a **Publish on Linetta Works** checkbox, shown once this
  device is connected to the site. It is off by default, and turning it on
  first reminds you to check for spoilers. A published sheet sends its name,
  aliases, role, summary, attributes, relationship names and its first
  reference image. Notes are never sent. Pick a cover from your gallery in
  the publish dialog's **World, characters and cover** section.
- Fixed: the text boxes in Story World and the character and storyline
  sheets could not be resized and used the manuscript's serif font. They now
  grow with their content, can be dragged taller, and use the UI font.
- Fixed: if undoing accepted outline suggestions failed twice in a row, the
  suggestions could be accepted again and create a duplicate scene. They now
  wait as "reverting · needs a check" until the app sorts them out from the
  outline itself, which it also does when it starts.

## v1.12.1 - 2026-10-25

- Fixed: the open-observations badge in the scene panel opened Story World
  with the continuity section collapsed, or not at all while the Fact Book
  was open. It now opens the continuity section on this scene's open
  observations.
- Fixed: the button that reopens a dismissed or resolved observation read
  like a status label. It now says **Reopen**.
- Fixed: undoing accepted outline suggestions could leave some of them stuck
  if a write failed partway. The undo now keeps them retryable.

## v1.12.0 - 2026-10-25

- **Where the story could go.** Ask the agent for possible branches of the
  next episode (the **Next development branches** chip does it in one
  click). It saves 2–5 continuations side by side: a premise, an
  episode-by-episode beat timeline and risk badges. Nothing is canon: the
  outline, the manuscript and Story World do not change. Open them from the
  command palette (**Open forecasts**) or the outline panel's header. Pick
  one and it goes into the agent's brief as a plan. To put it in the
  outline, ask the agent to propose it, then accept the scenes and beats in
  the suggestions inbox, where one click undoes them together. When the
  outline, the manuscript, Story World or your direction changes, a branch
  is marked stale and the sheet says what changed.
- **The agent can register a work on Linetta Works.** Ask it to publish an
  episode of a work that is not on the site yet. It writes or takes a blurb
  you approve, registers the work, then publishes the episode. It can also
  change the blurb or mark the work complete. Connecting your account is
  still yours to do in **Settings → Publishing**.
- Fixed: after the agent published an episode, the outline's publishing
  badges did not update until you reopened the work.

## v1.11.0 - 2026-10-25

- **Ask the agent about a passage.** Select text in a scene, right-click,
  and choose **Ask the agent**. The agent panel opens with the passage
  quoted above the message box. Ask about it, or say what to change. A
  change goes into that scene only. **Polish**, **Get feedback** and
  **Expand** fill in a request for you, and you still press send. The passage
  stays in the conversation as a quote, so a follow-up like "now make it
  shorter" knows what "it" is.
- **Writer's Direction.** The scene panel now starts with a **Current
  focus** for the work (what to concentrate on for the next few episodes)
  and **This scene's intent** (a one-line goal, what to keep, what to
  avoid). Only you write them. The built-in agent and connected MCP clients
  read them first and treat them as binding. Three written episodes after
  you set the focus, the app asks whether it still holds.
- **Continuity checks.** Ask the agent to check a scene's continuity (the
  **Check continuity** chip does it in one click). It holds the scene
  against Story World, your fact cards, earlier scenes and your direction,
  and records what it finds. Every finding quotes the scene exactly and
  points at something the work really has. The manuscript is not changed.
  Findings wait under **Story World → Continuity checks**, where you can
  dismiss or resolve them, and the scene panel shows how many are open.
- **Suggestions inbox.** Characters, places, relationships, fact cards and
  other world elements the agent draws from the manuscript now go to a
  suggestions inbox rather than straight into Story World. You accept,
  edit or reject them one at a time. A candidate that looks like someone
  you already have is flagged, and you can make it an alias instead of a
  duplicate. Small changes you ask for directly still apply right away.
- **Fill Story World after an import.** After you import a Markdown
  manuscript, Linetta offers to fill Story World from it. It shows the
  episode count and a rough token estimate before anything runs. The agent
  works episode by episode and sends what it finds to the suggestions inbox.
- **Settings → Tool budget** has a new **Check & propose** group. Turning it
  off removes the continuity and suggestion tools and their chips. Nothing
  already recorded is deleted.
- Publishing an episode to Linetta Works now uploads its illustrations as
  well. Readers see them in the same place as in the manuscript, and they
  are reviewed along with the text. An episode can carry up to 30 pictures.
  Pictures already on the site are not sent again.
- Fixed: opening a scene with @mentions or notes in Zen mode could save it
  as an empty scene. The editor now refuses to edit or save a scene it
  cannot fully read, and says so, instead of treating it as empty.
- Fixed: with **Codex** as the AI provider and no model chosen, requests
  failed on a ChatGPT account because the old default model is no longer
  offered. Linetta now uses the first model your account offers.
- Security: the engine is built with Go 1.27.3, which includes the October
  2026 standard-library security fixes.

## v1.10.0 - 2026-10-24

- **Illustrations.** Choose ChatGPT or Gemini under **Settings → Image
  generation** to draw pictures for your scenes. It is off until you choose
  one, and it uses the sign-in or key you already set up for that AI
  provider, with its own consent. A picture is drawn only when you press
  generate.
- **Draw this scene** in the editor's selection menu, **Draw an
  illustration** in the command palette, or the gallery opens the drawing
  dialog. Describe the scene and pick the characters (the ones mentioned in
  the scene are already picked). Then choose a single picture or four panels,
  the aspect, and whether to send reference images. **Build prompt** shows
  exactly what will be sent; you can edit it, and what you edited is what
  goes.
- Each work keeps its pictures in a gallery (the **Illustrations** button,
  or **Open illustration gallery**), up to 200 per work. The gallery shows
  the prompt each picture was drawn from and which model drew it. You can
  edit captions and delete pictures there.
- **Insert into scene** puts a picture into the manuscript at the cursor,
  where you can edit its caption. The gallery marks pictures **In use** and
  names the scene, and will not delete a picture a scene still uses.
  Character counts, search and replace ignore pictures.
- Markdown export carries the pictures inside the one `.md` file, and
  importing that file brings them back into the new work's gallery. Folder
  and Git sync write them as image files in a `<work>.images` folder beside
  the manuscript. Plain-text export and publishing to Linetta Works leave
  pictures out for now; the publish dialog says how many.
- An agent reading a scene sees each picture as an `[[illustration:…]]`
  line. Writing the line back keeps the picture where it was; dropping the
  line takes it out of the scene but leaves it in the gallery.
- A scene summary the built-in agent wrote is no longer replaced by the
  scene's first few sentences after the scene is edited. The next episode's
  context still gets that summary, marked as describing the earlier draft,
  until the agent writes a new one.
- The built-in agent now reads the work's context — your style notes
  included — before it writes or revises a scene in a turn, so a one-line
  fix follows your style notes too.
- With **Claude Code** as the AI provider, the model list now offers full
  model ids such as `claude-opus-5-5` after the `opus`, `sonnet` and `haiku`
  aliases, so you can pin an exact model. The list comes from the models your
  Claude Code has cached, a built-in list, and — if you also set up an
  Anthropic API key — Anthropic's own current list. The aliases still come
  first and still follow the newest model of each tier.
- Security: built with Go 1.26.10 and updated `rustls-webpki` and
  `webpki-root-certs`, for the advisories about a compromised intermediate
  certificate.

## v1.9.1 - 2026-10-19

- **Settings → Publishing** has a **Browse Linetta Works** button that opens
  the site in your browser, connected or not. It only opens the page; the app
  sends nothing to the site.

## v1.9.0 - 2026-10-18

- Publish episodes to [Linetta Works](https://works.marvin-42.com), a reading
  site for fiction written in Linetta, straight from the app. It is optional
  and off until you connect: under **Settings → Publishing**, read what
  publishing sends, agree, and connect your account in the browser by
  matching a confirmation code. Nothing is sent to the site before that, and
  afterwards only the episodes you publish.
- **Publish this episode…** in an episode's (or a scene's) outline menu, and
  in the command palette, opens the publish dialog. The first time a work goes
  up it asks for the blurb readers see and whether the work is ongoing or
  complete; title and genres come from the work. The dialog gives the
  episode's address to copy or open, and can make it private again.
- Once a work is on the site, the outline marks each episode **Public**,
  **Edited** (changed since you published it), **In review**, **Rejected** or
  **Private**. Publishing an edited episode again updates the same address.
  Episode numbers follow your outline; moving or inserting an episode
  renumbers the ones after it, and their old addresses redirect.
- If publishing fails — no connection, an episode too long for the site, the
  device disconnected on the web — your manuscript is left exactly as it was,
  the dialog says why, and you can try again.
- An agent you connected can see what is published
  (`linetta_publish_status`) and publish an episode when you ask
  (`linetta_publish_episode`), after you have connected and published the work
  once yourself. Every publish is in the activity log.
- The publish token is kept in the macOS Keychain or the Windows Credential
  Manager, or on Linux in a `publish-token` file only your user can read. The
  [privacy policy](docs/privacy-policy.md) now describes what publishing sends
  (section 3.5).

## v1.8.2 - 2026-10-17

- With Gemini, the built-in agent no longer stops when the model calls more
  than one tool at once — reading two scenes together, say. Gemini rejected
  the next step because each tool's result went back as a separate message;
  the results of one step now go back together
  ([#200](https://github.com/devlikebear/linetta/pull/200)).
- With Gemini and no model chosen, the agent now uses `gemini-3.8-flash`.

## v1.8.1 - 2026-10-17

v1.8.0 was never published as a release, so this is the first release with
the v1.8.0 changes below.

- Long conversations with the built-in agent cost less. Once a conversation
  outgrew the history the agent replays, the oldest message dropped out on
  every turn, so the AI service could not reuse anything it had cached from
  the turn before. The replayed history now keeps its starting point for as
  long as it fits
  ([#197](https://github.com/devlikebear/linetta/pull/197)).
- With Anthropic, a turn that calls tools many times — reading scenes,
  searching the manuscript — no longer resends everything read so far at full
  price on every step. Each step now marks the newest tool result for caching,
  so the next step reuses it
  ([#198](https://github.com/devlikebear/linetta/pull/198)).
- Updated rustls to 0.23.46 to pick up its security fixes
  ([#196](https://github.com/devlikebear/linetta/pull/196)).

## v1.8.0 - 2026-10-14

- Claude Code is now an AI provider. If Claude Code is installed and you are
  signed in to it, the built-in agent can run on your own Claude plan, with no
  API key: pick **Claude Code** under **Settings → AI provider**, where
  Linetta shows where it found the `claude` command (or that it did not), and
  use the connection test to check you are signed in. Linetta runs it with
  its own file, shell and web tools switched off, and with your own hooks,
  plugins and other MCP servers left out, so the agent works on your
  manuscript only through Linetta's tools — and what it sends goes to
  Anthropic. The model list offers Claude Code's own `haiku`, `opus` and
  `sonnet`. Not available in the Mac App Store or mobile builds, which cannot
  start another program
  ([#194](https://github.com/devlikebear/linetta/pull/194)).
- The agent panel shows which provider and model your next message goes to,
  under the message box, and you can change either one there without opening
  Settings. Only providers that are set up and agreed to can be picked; the
  others say they need setup. The choice is locked while a reply is running,
  since a change only applies from the next message
  ([#190](https://github.com/devlikebear/linetta/pull/190)).
- Fixed Google Gemini stopping with "Could not reach this AI service" when a
  reply took more than 30 seconds to begin — which is normal when the model
  writes a whole scene in one go. Gemini replies now run as long as they need,
  a reply that is cut off partway is reported instead of silently arriving
  empty, and two tool calls in one Gemini response no longer lose the second
  one ([#194](https://github.com/devlikebear/linetta/pull/194)).
- Error messages from AI providers now say what actually went wrong. A reply
  that took too long, a request the service refused, and a problem on the
  service's side each have their own message; until now all of them said to
  check your internet connection. The cause of a failed turn is also written
  to `logs/agent.log` in Linetta's data folder, so it can be looked into
  afterwards ([#192](https://github.com/devlikebear/linetta/pull/192)).
- Saving AI provider settings is now all or nothing. When the system keychain
  refused to store an API key, the rest of that save — the model, the address,
  your consent — used to be kept anyway; now nothing in it is
  ([#191](https://github.com/devlikebear/linetta/pull/191)).

## v1.7.0 - 2026-10-13

- The agent panel now knows when a turn is still running. A turn keeps going
  in the background when you close the panel or leave the work, but coming
  back used to show only the saved conversation and a guess ("may still be in
  progress") beside a send button that would be refused. The panel now picks
  the running turn back up — stop button, the reply streamed so far, and
  everything after — and the toolbar's agent button shows a dot while a turn
  is running, panel open or not
  ([#185](https://github.com/devlikebear/linetta/pull/185)).
- A running turn says so. The last line of the conversation shows what the
  agent is doing and for how long ("Thinking… 0:42"), so the minutes it can
  spend writing a whole scene into a single tool call no longer look like it
  has stopped. The conversation also follows new lines as they arrive, unless
  you have scrolled up to read.
- A turn that ends without an answer now tells you why. When the model
  returned nothing, or its response was cut off at the provider's output
  limit, the turn used to end silently: a column of "read" lines and nothing
  after. Both now leave a notice, as does a turn cut short because the app
  was closed on it, and sending "continue" picks the work up.
- What the agent says after using a tool now appears below that tool's line,
  where it happened, instead of being appended to its earlier message above.
- Raised the output limit for Anthropic models from 16,000 to 64,000 tokens.
  Rewriting several scenes in one response ran past the old limit and was cut
  off partway through, with nothing written. This applies to the current
  Claude families (Opus 4.6 and later, Sonnet 4.6 and later, Haiku 4.5, and
  the 5 series); other models and providers keep their own defaults. Long
  responses that used to be cut off now run to the end, so such a turn can
  use more output tokens
  ([#186](https://github.com/devlikebear/linetta/pull/186)).

## v1.6.0 - 2026-10-11

- The built-in agent no longer stops mid-job without a word. When a turn runs
  into its tool-call limit — or the same tool fails three times running — the
  agent now gets one last reply, with tools forbidden, to say what it finished
  and what is left, so the notice that points you at "the reply" has a reply
  to point at and sending "continue" picks the work up from there. The limit
  itself went from 24 tool calls a turn to 48: summarising every scene costs a
  read and a write per scene, and 24 cut a twelve-scene work off partway
  ([#173](https://github.com/devlikebear/linetta/pull/173)).
- You can set that limit yourself: **Settings → Tool budget → Tool calls per
  turn** (`agent_max_tool_calls` in `settings.json`), from 8 to 200, default
  48. Raise it to hand a long work over in one go; a higher limit also lets a
  single turn cost more. It applies to the built-in agent only — an external
  MCP client runs its own loop.
- Fixed the iOS app being killed at launch when built with Xcode 27: it now
  adopts the UIScene lifecycle (Tauri 2.12). Also on iOS, the white bands in
  the status-bar and home-indicator areas are gone, focusing a small input no
  longer leaves the page zoomed in, and a work card opens on the first tap
  ([#172](https://github.com/devlikebear/linetta/pull/172)).
- Built with Go 1.26.9, which fixes nine standard-library vulnerabilities in
  `net/http`, `net/textproto` and `crypto/tls`
  ([#174](https://github.com/devlikebear/linetta/pull/174)).

## v1.5.0 - 2026-10-06

- Linetta can update itself. **Check for Updates…** is in the tray menu and,
  on macOS, in the Linetta menu: it looks up the latest GitHub release, asks
  before downloading, and asks again before it installs and restarts, so
  nothing is replaced under your hands. It also checks once shortly after
  launch and offers each new release a single time. Every installer is signed
  with an update key and the app refuses a download whose signature does not
  match. Mac App Store installs are left to the App Store, and a build that
  cannot replace itself points you to the release page instead. This starts
  with the first release after v1.4.0 — v1.4.0 and earlier have no updater, so
  that one upgrade is still by hand.

## v1.4.0 - 2026-10-06

- Fixed Markdown export silently dropping formatting the editor lets you
  apply. Bullet and numbered lists (nested ones included), code blocks, inline
  code, strikethrough, underline and links were written as bare text, so an
  exported file — and every folder-sync and Git-sync copy — lost them, and
  importing it back gave you paragraphs. They are now written as Markdown and
  read back as the same nodes; blank lines inside a code block are kept, and a
  `# comment` in code is no longer taken for a chapter heading on import.
  Prose that merely looks like syntax (`- 그는 웃었다`, `1. 첫째`, a literal
  `*` or `_`) is backslash-escaped on export so it comes back as prose. The
  plain-text copy also dropped the text of code blocks; it keeps it now. A
  test holds the exporter's node list against the editor's real schema, so an
  editor extension added later cannot be forgotten the same way
  ([#160](https://github.com/devlikebear/linetta/issues/160)).
- `linetta_read_scene` takes an optional `format`. Leave it out (or pass
  `plain`) and the read is byte-for-byte what it was. Pass `markdown` and the
  scene comes back with the writer's headings, emphasis, lists, links, quotes
  and code intact, rendered by the same converter the Markdown export uses, so
  an agent carrying a scene out of Linetta no longer has to guess the
  formatting back in. It is a read format only: the write tools still take
  plain text, and `content_version` is the same for both
  ([#161](https://github.com/devlikebear/linetta/issues/161)).
- Added style rules and a style check. Style notes have always told an agent
  how your prose should read; nothing told you whether the prose it handed
  back did. Under Story World → Style rules and check you can now list
  phrases to keep out of a work and set a sentence-length limit, then check
  the open scene or the whole work. The check names each place a rule is
  broken — scene, paragraph, the phrase or the sentence's length, with an
  excerpt you can click through to — and never edits anything. It runs in the
  engine without a model, so the same scene and rules always give the same
  report, and with no rules saved it says nothing was checked rather than
  reporting a clean result. A new read tool, `linetta_analyze_style`, gives a
  connected or built-in agent the same check; judging tone stays with the
  agent and the style notes. Rules travel with library backups and restored
  works ([#162](https://github.com/devlikebear/linetta/issues/162)).
- An agent can now work out your style from what you have already written,
  so the style notes no longer have to start from a blank box.
  `linetta_analyze_style` also returns measurements of the scenes it reads —
  sentence lengths, how many sentences a paragraph holds, the share that is
  dialogue, the commonest sentence endings — counted in the engine without a
  model. A new write tool, `linetta_propose_style_profile`, saves the agent's
  description as a draft of at most 2,200 characters. A draft is the agent's
  reading and not your wish, so it is kept apart: it is in neither your style
  notes nor any story brief until you approve it. Story World → Style shows a
  waiting draft, lets you edit it, and then adds it after your notes, replaces
  them with it, or discards it; the same section now lets you edit the style
  notes themselves, which the app had no place for before. No MCP tool
  approves a draft, in any mode
  ([#163](https://github.com/devlikebear/linetta/issues/163)).
- Story World now scrolls as a whole under its header. Its sections above the
  list could be opened taller than the panel and were cut off.

## v1.3.0 - 2026-10-05

- Added character visual sheets, up to eight reference images per character,
  and a work-wide illustration style guide. The images travel with library
  backups and restored works. Two read tools expose the designs and build
  single-illustration or four-panel prompts from the writer's own descriptions
  ([#154](https://github.com/devlikebear/linetta/issues/154)).
- Fixed missing outline controls and inspector positioning on full-width iPads,
  and aligned outline behavior with the compact layout on landscape iPhones.
- Aligned the app and embedded engine on iOS/iPadOS 15.0, and made local and CI
  iOS builds use the SwiftPM builder required by the current Swift bridge when
  running Xcode 27. Native input and signed distribution QA remain pending.

## v1.2.2 - 2026-09-10

- Fixed five ways the editor could lose or overwrite what you typed, all in
  the same save path. Toggling focus mode rebuilt the editor from the scene
  as it was on load, discarding every edit since; entering ZEN did the same.
  The last few keystrokes were dropped when you went back to the library,
  jumped to another work from search, opened Threads or Settings from the
  palette, or pressed `Cmd/Ctrl+R`, because the pending autosave was
  cancelled rather than flushed. A failed save replaced the whole screen
  with an error and unmounted the editor with your unsaved text in it; it is
  now a line beside the editor, and a version conflict says so in its own
  words. A save that finished after you had typed again marked the scene
  clean, so an external change could reload over the newer text; the
  editor now tracks an edit revision and only clears the flag for the
  revision it actually saved (ZEN never set the flag at all — it does now).
  And batch replace checked the scene's version before writing but wrote
  unconditionally, so a save landing in between was overwritten; the write
  is now version-checked too
  ([#103](https://github.com/devlikebear/linetta/issues/103),
  [#104](https://github.com/devlikebear/linetta/issues/104),
  [#105](https://github.com/devlikebear/linetta/issues/105),
  [#106](https://github.com/devlikebear/linetta/issues/106),
  [#107](https://github.com/devlikebear/linetta/issues/107)).
- Trimmed the descriptions of three MCP tools — `linetta_apply_story_ops`,
  `linetta_edit_skill` and `linetta_read_skill` — that had grown to restate
  their own JSON schema (field lists, an apology for having no list tool) on
  top of the workflow guidance an agent actually needs. Measured by
  `MeasureToolBudget`, the three together dropped from 8,282B to 7,120B, and
  the full 19-tool set a built-in or external agent is handed dropped from
  27,687B to 26,525B. The workflow sentences that only live in these
  descriptions — outline-structural batches are all-or-nothing and return
  `undo_batch_id`, entity/thread/beat/fact/memory changes are not
  batch-undoable, scene prose goes through `linetta_write_scene` instead —
  are unchanged. Part of [#90](https://github.com/devlikebear/linetta/issues/90)
  ([#132](https://github.com/devlikebear/linetta/issues/132)).
- A scene the agent wrote can now be reverted from its tool line, the same
  way an outline batch already could. The agent panel only offered an undo
  button when a tool call returned `batch_id`, but `linetta_write_scene` and
  `linetta_revise_scene` — the agent's most common action — return
  `snapshot_id` instead, so the "click undo on the line you just watched
  change" flow the design doc promises never fired for prose — tracked as
  [#112](https://github.com/devlikebear/linetta/issues/112). The panel now
  offers undo whenever a line carries either.
- Restoring a single work from a backup now brings its work notes back with
  it. 1.2.0 added per-work **work notes** (`agent_memory`, scope
  `work_notes`) but `MergeProject`, the per-work restore path, copied only the
  work's own tables and left memory out, so a restored work came back with
  its notes silently empty — tracked as
  [#116](https://github.com/devlikebear/linetta/issues/116). The startup
  recovery screen, which replaces the whole library file, was never affected.
  The global **writer profile** stays with the library and is never copied or
  duplicated by a per-work restore.
- Fixed a skill whose file is gone from `<app data>/skills/` being
  unreachable in Settings → Skills — no row, and no way to see it ever
  existed. The daily backup still does not carry that folder, only
  `library.db` (`VACUUM INTO`, nothing else under the data directory), so
  that has not changed; what changed is that skill_snapshots' own row for the
  name — landed by every write and delete, whether or not its file survives —
  is now something the pane can reach. Settings → Skills lists any such name
  under "Skills that survive only in history," and opens the same history
  panel and the same restore button every other skill uses: `skills.restore`
  could already recreate a skill from a version row, it just had no name to
  restore ([#119](https://github.com/devlikebear/linetta/issues/119)).

## v1.2.1 - 2026-09-09

- Added an **Agent** button to the workspace toolbar, beside Contextual edit,
  Story World and Fact Book. 1.2.0 opened the built-in agent's panel only from
  `Cmd/Ctrl+J` and the command palette, so a writer who installed it saw no
  sign of the feature the release was about. The button shows only in builds
  that carry the agent, like the panel itself.

## v1.2.0 - 2026-09-09

- Added a built-in AI writing agent: connect a provider — sign in with a
  ChatGPT account, or add an API key for Anthropic, Google Gemini, or an
  OpenAI-compatible endpoint — and open the panel with `Cmd/Ctrl+J`. Consent to
  send your writing to a provider is given separately for each one.
- Added ChatGPT (Codex) sign-in inside the app, so connecting it no longer
  needs the Codex CLI installed. Tokens are kept at
  `<app data>/codex/auth.json` with owner-only permissions (0600), in the same
  file format the Codex CLI uses for its own login, so the two can share one
  sign-in — except in the Mac App Store build, which is sandboxed and cannot
  read `~/.codex`, and so needs its own sign-in.
- The MCP activity log now records whether the built-in agent or an external
  client made each tool call. Activity entries and the `mcp.changed`
  notification both carry a new `source` field for it.
- The built-in agent has no tool surface of its own: it is a client of
  Linetta's own MCP server, reaching the same tools external clients use,
  rather than a second set built for it.
- The consent text you tick before connecting a provider now spells out what
  the agent's tools can actually read — any scene in any work, not only the one
  you have open, plus summaries, the outline, manuscript-wide search, the
  character, plot and fact cards, remembered facts, and the list of your works.
  The behaviour did not change; the sentence you agree to now matches it.
- An agent now keeps two short, curated memories: a **writer profile** (1,400
  characters) for how you work, and **work notes** (2,200 characters) for each
  work. Both are pasted whole into the built-in agent's system prompt at the
  start of every turn with a line saying how much of the budget is used, and
  both appear in the story brief an external MCP client reads. A new
  `linetta_edit_memory` tool records into them with `add`, `replace` and
  `remove`; like every other write tool it is registered only in full-access
  mode, and a client pinned to a single work is refused on the writer profile.
  Settings → Memory shows both as textareas you can rewrite yourself.
- The writer profile is **global**: it is not scoped to the work you have open.
  Something an agent records there while working on one book is in the system
  prompt of every other book, and in the story brief a connected client
  receives on any work. Work notes stay with their work. The consent text for a
  provider and for MCP now says so.
- Both memories live in `library.db`, so the daily backup carries them. The
  per-work restore below does not yet: bringing a single work back from a
  backup returns it without its work notes, which is tracked as
  [#116](https://github.com/devlikebear/linetta/issues/116). The startup
  recovery screen, which replaces the whole library file, does bring both back.
  The unbounded `memory/experiences.jsonl` recall is unchanged and still
  appears in the story brief — alongside both curated documents for an external
  client, and on its own for the built-in agent, which already carries them in
  its system prompt.
- An agent now also keeps **skills**: short how-to documents about method
  rather than about the story. Each is a plain `SKILL.md` file with
  agentskills.io YAML frontmatter in its own folder — `<app data>/skills/<name>/`
  for a skill that applies to every work, `<app data>/skills/works/<project
  id>/<name>/` for one work — so you can edit them in any editor, keep the
  folder in git, or point your own Claude Code at it. At most 40 per scope,
  200 characters of description and 8,000 of body.
- Only the names and descriptions of enabled skills go into the built-in
  agent's system prompt and into the story brief an MCP client reads; the body
  is fetched on demand. Two new tools: `linetta_read_skill`, a read tool
  registered in read-only mode as well, and `linetta_edit_skill`, a write tool
  registered only in full-access mode. A client pinned to a single work can
  write a skill for that work and is refused on a global one, exactly as it is
  on the writer profile. That makes ten read tools and nine write tools.
- **A skill under `skills/<name>/` is global**, like the writer profile: it is
  offered on every work, not only the one you have open. The consent text for
  a provider and for MCP now says so.
- **An agent writes a skill without asking.** There is no approval gate. What
  you get instead is a badge on every skill saying whether you or an agent
  wrote it, a version of every write you can read and revert to, and one
  switch that takes a skill out of the prompt without deleting it — all under
  Settings → Skills, where you can also write and edit skills yourself.
- Added a self-review that costs an extra model call. After a turn in which
  the built-in agent executed eight or more tool calls, and after your reply
  has already been sent, Linetta asks the same provider and the same model, in
  a separate request, whether the turn taught it a technique worth recording
  or showed a skill to be wrong. Most turns answer "nothing" in one round
  trip; one that writes a skill costs up to five. It is on by default and your
  provider meters it like any other call — Settings → Skills → "Learning from
  its own work" (`agent_self_review_enabled`) turns it off, and off means the
  call is not made.
- Added a **tool budget** you can spend: every tool's full description travels
  in every request, and the memory tool plus the two skills tools are about a
  fifth of Linetta's nineteen. Settings → Tool budget says how many tools the
  agent currently gets and what each group costs, and switches either group
  off — for the built-in agent and for any MCP client alike
  (`memory_tools_enabled`, `skill_tools_enabled`; both on by default, so
  nothing changes unless you open the pane). Switching a group off also
  removes the instructions that name its tools. With the memory tool off the
  recorded documents are still read back to the agent, which simply cannot add
  to them; with the skills tools off the skill list goes too, because a list
  with no way to open a body is only names. Nothing is deleted either way, and
  either switch takes effect on your next message rather than at the next
  restart.
- Skills live in files, and **the daily backup does not carry them**: it is
  `VACUUM INTO` on `library.db` and copies nothing else under the data
  directory. It does carry their history — every write and delete lands a row
  holding that skill's whole text in `library.db`. So a skill you only ever
  hand-wrote into the folder has no row anywhere, and a skill whose file is
  gone is not listed in Settings → Skills, which is also the only way to reach
  its history. Copy the folder yourself or keep it in git; tracked as
  [#119](https://github.com/devlikebear/linetta/issues/119).
- Fixed facts remembered before 1.0 being unreachable. 1.0 changed where
  `memory/experiences.jsonl` is looked for without moving the file, so every
  fact the retired companion had been told to remember sat in
  `<app data>/companion/<project id>/` where nothing read it, and the story
  brief's `## Memories` section was silently empty. Linetta now moves those
  directories into place at startup and removes the emptied `companion` folder.
  Nothing is merged: a project that already has memories in the new location is
  left untouched, along with its old directory
  ([#114](https://github.com/devlikebear/linetta/issues/114)).
- Fixed Linetta refusing to open its settings on Linux for anyone who had
  entered an API key before 3 June 2026. Those builds wrote the key in plain
  text into `settings.json`; the move into secure storage has nowhere to go on
  a platform with no credential store, and that failure came back out of the
  load, so every other preference in the file was unreachable too. The load now
  always completes and the key is left exactly as it was found — neither moved
  nor quietly deleted. Settings → AI provider says the key is still there, says
  where the file is, and offers to delete it; it also says plainly that a key
  left in that file does nothing, because Linetta reads provider keys only from
  the OS credential store
  ([#113](https://github.com/devlikebear/linetta/issues/113)).
- Fixed the model list for a ChatGPT (Codex) sign-in never loading, and the
  failure saying to sign in again when the sign-in was fine. The list was
  asked of the wrong host with the wrong caller version — a request that
  either got a 401, which then spent a perfectly good refresh token, or a 400.
  It now comes from the same backend the chat goes to and lists what that
  account can use, `gpt-6-astra` first. A model list that still will not load
  now says so, and says what to do — type a model name you know, or leave the
  field empty for the provider default — with the reason after it rather than
  as the headline ([#126](https://github.com/devlikebear/linetta/issues/126)).
- Settings panes added since 1.1 — AI provider, Memory, MCP, Sync, Backup —
  now read like the rest: help lines, counters and errors at the same small
  muted size, buttons on the same style, and the provider chips on the same
  segmented control.

## v1.1.0 - 2026-08-31

- Export now carries the whole work: synopsis, plot threads and beats, fact
  cards, margin notes, style notes, and each scene's status and summary ride in
  the markdown frontmatter, and import restores all of it. Git and folder sync
  write the same complete files.
- Restore no longer means replacing the library. Settings → Backup lists every
  backup, shows the works inside one, and brings a chosen work back as a new
  project — nothing you are writing now is touched, and a safety snapshot is
  taken first.
- Linetta can stay running in the system tray after the window closes, so a
  connected agent never loses its MCP connection, and can start hidden at
  login. Both are opt-in toggles under Settings → Run in background.
- Settings got a sidebar: App / Writing / Connections / Data categories replace
  the single long page.

## v1.0.0 - 2026-08-29

Linetta is a writing tool. It no longer talks to a language model.

- Removed the built-in AI companion, the provider settings, and every path that
  sent a manuscript to a third party. Linetta stores no API keys and calls no
  models.
- Added an MCP server hosted inside the app, so the agent you already run —
  Claude Code, Claude Desktop — can read and write the work directly. It is off
  until you consent, binds `127.0.0.1` only, and needs a token generated on your
  machine. `read_only` mode omits the writing tools entirely.
- Every change an agent makes is snapshotted before it lands and recorded in an
  activity log. A restructuring of the outline can be undone as one batch while
  the app stays open; a rewritten scene is restored from its version history.
  A scene you are part way through editing is never replaced behind your back.
- Scene summaries no longer need a model: a short scene is its own summary, a
  longer one keeps its opening, and an agent can replace either with a real one.
- The Fact Book is now a place to record what you checked and where, rather than
  to ask. Cards are readable by a connected agent.
- Existing companion conversations are preserved. Settings → Backup can export
  every project's transcript and remembered facts as one markdown file.
- Provider API keys already in your OS keychain are left untouched; remove them
  there if you want them gone.
- `Cmd/Ctrl+J` and `Cmd/Ctrl+I` are unbound.
- Added a Story World panel: the characters, places, items and concepts your
  work has registered, with per-kind lists, search across names and aliases, and
  a click through to the record. When an agent creates three characters, there
  is now somewhere to go and look.
- Registered names appearing in your prose are noticed as you write, instead of
  waiting for you to press a scan button. They are counted, not linked — a
  homonym would be linked to the wrong record, so applying stays your call.
- Engine failure and import messages now speak the reader's language. They were
  Korean sentences written in the engine, which an English or Japanese writer
  saw verbatim. So do the section headings in an exported manuscript, and the
  companion archive. Import reads all three, so a file exported in one language
  still opens after you switch.
- Fixed a character marked Protagonist counting for nothing unless you write in
  Korean. The engine matched core story roles against Korean labels only, so a
  connected agent asking for story context got a work with no cast.
- Markdown export says where the file landed, and names the sync folder when it
  landed in one.

## v0.9.6 - 2026-08-22

- Fixed folder sync and backup restore on Windows, which failed on every write because the atomic-write flush ran on a read-only file handle.
- Fixed the OpenRouter sign-in flow, which never opened a browser on Windows and left the writer to follow the fallback link by hand.
- Ran the verification gate on Windows in CI, and included the Tauri shell's Rust unit tests in it, so platform regressions are caught before a release.

## v0.9.5 - 2026-08-22

- Made Windows a working development and runtime target: LF checkouts, a debug-build fix for the embedded engine DLL, and Claude Code CLI detection that no longer relies on Unix permission bits.
- Added a Windows Credential Manager backend so API keys can be stored outside macOS; key-storage copy now names the platform's own store.
- Fixed the OpenRouter model list, which returned nothing once the API began reporting structured pricing values.

## v0.9.4 - 2026-08-03

- Updated React Router to address current client-routing security advisories and added a guard that rejects the RSC-only audit exception if RSC APIs are introduced.

## v0.9.3 - 2026-08-03

- Fixed AI provider connection tests to honor explicit data-sharing consent for the active provider without reusing consent across providers.

## v0.9.2 - 2026-07-14

- Prevented stale autosaves from overwriting another scene by serializing per-scene writes and enforcing optimistic content-version checks.
- Added verified daily and pre-migration backups, full-library `.linetta` recovery snapshots, startup restore controls, and atomic sync/import writes with partial-failure reporting.
- Required explicit, revocable consent before manuscript content is sent to a selected AI provider, and aligned the in-app disclosure and Korean/English/Japanese privacy policy.
- Narrowed renderer IPC and file-opening access, preserved structured RPC errors, aligned localization catalogs, and added lint and dependency-audit gates to CI.

## v0.9.1 - 2026-07-05

- Localized every AI surface for the selected app language (Korean/English/Japanese): the companion, inline editor AI, contextual edit, and Fact Book now build prompts and reply in the app language, including tool status text, apply results, and query outputs.
- Translated canonical outline node labels (부/장/씬, 권/화) in AI prompts and the workspace UI, so an English or Japanese UI shows Arc 1/Episode 1 or 第1巻/第1話 instead of raw Korean labels.
- Added English and Japanese keywords to the companion's intent detection so requests like "rewrite this scene" or 「書き直して」 apply changes directly, matching the Korean behavior.
- Added an English (U.S.) App Store listing.

## v0.9.0 - 2026-06-24

- Promoted desktop distribution to a public release: the macOS app is Developer ID signed and notarized through the Homebrew tap, with Windows (NSIS/MSI) and Linux (AppImage/deb/rpm) prebuilt installers published on every GitHub Release.
- Updated the README install guide to document the notarized macOS path and removed the obsolete quarantine workaround.

## v0.8.5 - 2026-06-23

- Improved the companion action picker with clearer current-scene and whole-work action scopes, plus persistent curated actions after a choice is used.
- Refined the OpenRouter beginner path with smarter model presets, friendlier credit/key-limit errors, and connection tests that avoid leaking raw provider JSON.
- Fixed Tauri dev/build invalidation so embedded Go engine changes are rebuilt when internal engine files change.

## v0.8.4 - 2026-06-22

- Added inline OpenRouter API key entry, model selection, model refresh, and connection testing to the beginner AI setup wizard.
- Loaded available OpenRouter models from the OpenRouter API while keeping `openrouter/auto` as the safe default.
- Compacted the companion AI setup dialog with tabbed setup choices, collapsed steps, and bounded modal height so it no longer gets cut off.

## v0.8.3 - 2026-06-21

- Replaced raw companion AI setup failures with a guided recovery card that preserves the blocked prompt for retry.
- Added a reusable AI setup surface with a beginner OpenRouter path, subscription guidance, and advanced direct-key options.
- Added OpenRouter provider support with OAuth PKCE connection, Keychain-backed key storage, model defaults, and key limit/credit status checks.

## v0.8.1 - 2026-06-21

- Restored Windows desktop CI packaging with NSIS and MSI installers.
- Build the embedded Go engine as `linetta_engine_ffi.dll` on Windows and load it at runtime to avoid MSVC c-archive link failures.
- Documented the Windows embedded-engine packaging path and added distribution validation coverage for the DLL bundle.

## v0.8.0 - 2026-06-21

- Embedded the Go engine in-process through a C ABI for desktop and mobile builds, removing the packaged desktop sidecar path.
- Added iOS xcframework and Android shared-library build scripts, mobile engine CI, and manual mobile release workflows.
- Added responsive Workspace coverage for mobile-sized screens and release smoke tooling for iOS simulator and Android APK/AAB packaging.

## v0.4.17 - 2026-06-14

- Made companion scene-writing and scene-edit requests transactional, so current-scene text changes require verified `set_scene_text` application instead of accepting model-only success claims.
- Added explicit companion scene intents, apply readback metadata, and current-editor refresh from verified changed-node events.
- Added retry handling for failed companion scene edits and kept failed proposal applications from refreshing as successful.

## v0.4.16 - 2026-06-14

- Kept long companion responses attached to the project session when the companion panel is closed or remounted, so completed replies and apply proposals are still visible when the writer returns.
- Added project-aware companion stream events so background companion runs can be routed safely across panel and screen changes.
- Serialized SQLite access through one connection and closed Fact Book cursors before nested source queries to avoid `SQLITE_BUSY` and single-connection deadlocks.

## v0.4.15 - 2026-06-14

- Turned the companion empty state into a writer action palette for continuing a scene, smoothing dialogue, raising tension, checking continuity, shaping the next-episode hook, and finishing an episode.
- Fixed companion proposal handling so `set_scene_text` scene-replacement ops from proofread/rewrite flows are preserved and labeled as current-scene text replacement instead of exposing raw op names.
- Replaced raw companion tool capability chips with writer-facing labels while keeping search, URL reading, apply-ops, context, and image attachment controls available.

## v0.4.14 - 2026-06-12

- Fixed the "이번 화" character count in the editor footer and ZEN mode summing the whole 권 when writing in a leaf episode created directly under an arc.
- Showed the episode character gauge on leaf episodes in the outline rail, matching container episodes.
- Seeded new webnovel projects with a `1권 > 1화` outline instead of a root `씬 1` so the first keystroke lands in an episode.

## v0.4.12 - 2026-06-07

- Fixed the Windows desktop build that broke in v0.4.11: bumped the bundled `tars` engine to v0.34.0, whose `claude-code-cli` process-teardown used unix-only syscalls. Updated to tars v0.34.1, which builds for Windows again. macOS and Linux were unaffected.

## v0.4.11 - 2026-06-07

- Upgraded the bundled `tars` LLM engine to v0.34.0: `claude-code-cli` runs are now bounded by a timeout (`CLAUDE_CODE_CLI_TIMEOUT`, default 5m) and a hung run no longer blocks until cancelled, descendant processes are killed as a group, and per-call startup is ~1s faster.

## v0.4.10 - 2026-06-07

- Recovered leaked `linetta_apply_ops` JSON into applyable Fact Book proposal cards instead of showing raw tool payloads.
- Wrapped long Fact Book assistant text, source URLs, and proposal cards so feedback stays inside the side panel.
- Added a Fact Book retry action for failed source URL saves so writers can search for an alternative source without restarting the review.

## v0.4.9 - 2026-06-07

- Added story-element presets for items, skills, magic, abilities, and relationship labels in the Entity Sheet.
- Extended companion story-state tools so worldbuilding elements can store structured attributes such as effects, costs, triggers, limits, and weaknesses.
- Renamed entity and AI context surfaces toward story/worldbuilding elements so items and concepts appear alongside characters and places.

## v0.4.7 - 2026-06-06

- Added companion context inspection, per-message copy controls, and image attachments from file upload or clipboard paste.
- Added outline inspection and repair tools that preserve node content while moving, restoring, renumbering, and undoing structure changes.
- Improved outline editing controls for parts, chapters, and scenes, including scrollable repair issue lists for long diagnostics.

## v0.4.6 - 2026-06-06

- Improved Fact Book source saving with direct URL fallback, clearer in-panel failure feedback, and web search API key connection testing.
- Added editor selection actions for fact-checking selected blocks and replacing selected text with AI.
- Added Linetta frontmatter metadata to markdown exports so imported markdown restores characters, places, and relationships instead of treating metadata appendices as scenes.

## v0.4.5 - 2026-06-05

- Added a Fact Book persistence layer with sourced fact cards for project-wide and scene-linked claims.
- Added companion support for creating sourced fact cards and reusing saved Fact Book context in later responses.
- Added a Workspace Fact Book panel with current-scene review prompts, source links, deletion, and localized UI copy.

## v0.4.4 - 2026-06-05

- Added a Homebrew cask post-install step that clears the macOS quarantine attribute for hobby releases that are not notarized yet.
- Kept optional Developer ID signing and notarization support in the release workflow for a future public distribution path.

## v0.4.3 - 2026-06-04

- Added written draft excerpts to companion context so character, relationship, and scene analysis can use the actual manuscript text.
- Saved the current editor document immediately before companion sends to avoid stale or missing draft context.
- Added an outline-building companion prompt example and made the companion composer grow for multi-line prompts.

## v0.4.2 - 2026-06-04

- Added companion empty-state prompt examples and a built-in tool help toggle.
- Added companion help copy for `web_search`, `web_fetch`, and `linetta_apply_ops` in Korean, English, and Japanese.
- Fixed OpenAI Codex ChatGPT-account connections by defaulting to `gpt-5.3-codex-spark` and replacing the unsupported legacy `gpt-5.3-codex` setting.

## v0.4.1 - 2026-06-04

- Added Windows and Linux release packaging for NSIS, MSI, AppImage, deb, and rpm bundles.
- Added winget manifest rendering and Flathub submission starter metadata.
- Added distribution metadata validation for release automation.

## v0.4.0 - 2026-06-03

- Added a guided onboarding tour for first-run users across the library and workspace.
- Added Settings controls to enable or disable automatic tours and replay the tour manually.
- Added persisted tour state so completed or skipped tours stay dismissed until the tour version changes.
- Localized onboarding tour copy in Korean, English, and Japanese.

## v0.3.0 - 2026-06-03

- Added Korean, English, and Japanese app UI language support with Korean as the default.
- Localized workspace, settings, search, AI generation, companion, entity, relationship, thread, version, import, and engine-gate surfaces.
- Added language-aware display for default scene and chapter labels without mutating stored manuscript data.

## v0.2.16 - 2026-06-03

- Added a beginner AI setup wizard with official setup links for OpenAI Codex, OpenAI API, Claude API, and Gemini API.
- Added a Settings connection test for the active AI provider.
- Moved provider and web-search API keys out of `settings.json` into macOS Keychain with redacted Settings responses.
