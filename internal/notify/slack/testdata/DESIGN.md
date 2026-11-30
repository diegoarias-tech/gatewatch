# Slack alert design

The rules the Slack alerts follow, one line each.

- **N1** The digest is named `Failed SSH logins on <host>` in its card and its preview, the same every run; its counts follow the name.
- **N2** Every incident has the same parts in the same order: the heading, who did what in chips with the place of a remote address, the reasons on one line, the session's steps, and the footer. A part with nothing in it is left out.
- **N3** No repeated reasons: a reason that only restates the heading is dropped, and the digest total sits only in its footer.
- **N4** The subject line states facts read from the host (account, address, key, process); the only reasoning is the scorer's own reasons, on their own line.
- **N5** No legends or units lines: field labels are single words and the timeline offsets need no legend.
- **N6** No charts, so no scale to fix.
- **N7** The bar carries severity from the status colors in `style.go`; grey cards (watcher lifecycle, digest) take `#a7aeb1`; no status hue is used for decoration.
- **N8** An empty digest is never sent (`Digest` returns early when it is empty).
- **N9** Link and media unfurling are off on every message.
- **N10** An incident is one message, posted once and edited in place as it grows and closes; webhook mode cannot edit, so it posts one short follow-up per update.
- **N11** The state is a label: it leads the footer (`OPEN`, `UPDATED`, `CLOSED`) and the preview (`[OPEN]`), and `TEST` or `PASSED` leads the test message's footer.
- **N12** Every title names the kind first: `SSH login as`, `Failed privilege escalation by`, `Watched file`, `New listening port`.
- **N13** The preview is the card's own fallback, never a top-level text, so the channel never shows the title twice; it is written for the lock screen: state, severity in words, then one plain sentence; a follow-up previews its new step.
- **N14** Slack's `ok: false` fails the call, not only a non-200 status.
- **N15** The incident key names the kind, the host and the target, never a run id; the spool keys every edit by it.
- **T5, T6, T13** Hues are the resolved dark-mode values of `--destructive`, `--warning`, `--info`, `--success` and `--muted-foreground`, chosen by meaning.
- **T10, T11** Each line keeps one size; the headline is the boldest thing in the card, and severity is never smaller than the text beside it.
- **T16** Footers are one-line fragments joined by pipes; this project uses no middot.
- **Emoji** One per message, the first character of its heading, chosen by kind; a flag may name the country of a remote address, and the digest names countries without flags. Severity, reasons and steps carry none. `TestOneEmojiLeadsTheHeading` holds every message to it.
- **Chips** The account, address, key, path, port and process are code chips, which keep host text inert; a step's offset is a chip too.
- **T18** No em dash or en dash anywhere in rendered text; truncation uses a single ellipsis.
- **Severity** Always in words, never an emoji, so the bar's hue and the word carry it.
- **Addresses** A private, loopback, CGNAT or ULA address reads `Local network` instead of a country, in alerts and in digest rows.
- **Truncation** Every text is cut to Slack's block limit on a rune boundary, never through an escape entity; the timeline stops at 25 steps with a count of the rest.
- **ST6** A failed post is an error returned to the caller, never a silent empty message.
