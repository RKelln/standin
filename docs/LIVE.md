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
| `{"op":"restore","text":"...","hold":["KEY"]}` | `text` with real values back, and `left`: stand-ins not put back (made up, held, or inside a link). |
| `{"op":"common","words":["grace","bolat"]}` | `common`: for each word, whether it is in the English word list. `first`: whether it is on the first-name list. |
| `{"op":"people"}` | `people`: each listed person, with their stand-in and name forms. |

`why` is a pattern's name, `known value` (with its `standin`), or a word group: `unusual`, `name-like`, `calendar`.
`find` only reports. You decide what to hide, and the person should have a say.

A place to swap is one of:

- `{"start":3,"end":15,"category":"PERSON"}`: a value. Places must be in order and must not overlap.
- `{"start":20,"end":25,"standin":"[PERSON_1]","part":"FIRST"}`: part of a listed person's name (`FIRST`, `LAST`, `NICK`, or `FULL` when the short name was listed first).

The number ties forms together. `[FIRST_1]` and `[PERSON_1]` are one person. An added letter (`[PERSONB_1]`) is the same
value written another way, so restore gives back every letter.

Send valid UTF-8. Text that already holds something shaped like a stand-in is left as it is, and `restore` will fill it in.
