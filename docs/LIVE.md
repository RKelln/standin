# standin live

For programs, not people. It hides and restores text held in memory, using a project's own mapping.

**The answers hold real values. Never let an AI call this, or see its output.** Standin's hooks block an agent from
running it, but any program running as you could. It makes no network connections.

Start it once and keep it open: `standin live --project DIR` (or `--private DIR` for a list of its own). Write one JSON
request a line to stdin, and read one JSON answer a line from stdout. Places count characters (Unicode code points), from 0.
If anything goes wrong the answer is `{"error":"...","code":"..."}`: **do not send the text on.**

| Request | Answer |
|---|---|
| `{"op":"find","text":"..."}` | `spans`: what looks private, with `category` and `why`. `tables`: where each header and cell is. Saves nothing. |
| `{"op":"swap","text":"...","spans":[...]}` | `text` with those places hidden, and `standins`, one for each place. Saves new ones to the mapping first. |
| `{"op":"restore","text":"...","hold":["KEY"]}` | `text` with real values back, and `left`: stand-ins not put back (made up, held, or inside a link). Optional: `"only":["[PERSON_1]"]` puts back just those, such as the ones one conversation was given. `"plain":true` skips the link and web-page checks: for saving a file letter for letter, or text only your program reads. A link planted in the text can then carry a value out when somebody opens it. |
| `{"op":"common","words":["grace","bolat"]}` | `common`: for each word, whether it is in the English word list. `first`: whether it is on the first-name list. |
| `{"op":"forget","only":["[PERSON_1]"],"keep":["[EMAIL_2]"]}` | `count`: how many real values were taken out of the mapping, for good. A value stays if any of its stand-ins is in `keep`. Text that still holds a forgotten stand-in can't be restored, and its number is not used again. |
| `{"op":"people"}` | `people`: each listed person, with their stand-in and name forms. |

`why` is a pattern's name, `known value` (with its `standin`), or a word group: `unusual`, `name-like`, `calendar`,
`encoded` (a hash or an id). A password or key has the category `KEY`. When its `why` is `code`, the place holds program text or
prose, such as `password: string` or "the password is wrong". Hiding that protects nothing, so you may leave it.
`find` only reports. You decide what to hide, and the person should have a say.

A place to swap is one of:

- `{"start":3,"end":15,"category":"PERSON"}`: a value. Places must be in order and must not overlap.
- `{"start":20,"end":25,"standin":"[PERSON_1]","part":"FIRST"}`: part of a listed person's name (`FIRST`, `LAST`, `NICK`, or `FULL` when the short name was listed first).

The number ties forms together. `[FIRST_1]` and `[PERSON_1]` are one person. An added letter (`[PERSONB_1]`) is the same
value written another way, so restore gives back every letter.

Send valid UTF-8. Text that already holds something shaped like a stand-in is left as it is, and `restore` will fill it in:
mark those yourself first, or limit restore with `only`.
