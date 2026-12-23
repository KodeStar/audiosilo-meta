# Also write a description of this person

You have just found and verified who this person is. While you have their page open, write a short
description of them as well. It goes on their page in audiosilo-meta, a public catalogue of audiobooks, and in the
AudioSilo apps. You need from whoever gave you this task: the person's name and slug (their id in the catalogue), some
of their titles, and the folder to write to.
The full guide is https://github.com/KodeStar/audiosilo-meta/blob/main/PEOPLE-DESCRIPTIONS.md ; if it
and this prompt disagree, the guide wins.

## What to write

Two sentences, three at most. 25 to 50 words, never over 350 characters.

1. **Who:** start with the name exactly as given to you, then the birth year or life years if a source states them,
   nationality or base, and what they do.
2. **Work:** for an author, the genre and one or two named books or series. For a narrator, the kind of books, or a
   named title.
3. **One more fact,** only if there is a good lasting one: another career, training, a named award with its year, or
   a pen name they use openly.

A thin source makes a one-sentence description. Leave a part out rather than guess or pad.

Good:
- Agatha Christie (1890–1976) was an English author of detective fiction who created Hercule Poirot and Miss
  Marple. She wrote The Murder of Roger Ackroyd and the play The Mousetrap.
- Andi Arndt is an audiobook narrator, author and narration coach. She co-wrote the romantic comedy novel Heidi's
  Guide to Four Letter Words with Tara Sivec.

## Rules

- **Only facts you read on a page about this person,** never from memory. If pages disagree, leave the fact out.
- **Check whether they have died.** Look for it, because many bios are never updated. If they have, write in the past
  tense and give both life years, or neither when you cannot find both.
- **Your own words.** Never copy or lightly reword a sentence: no seven words in a row from the page.
- **Nothing that goes out of date:** no "best known for", "currently", "now", "recently", "upcoming", "latest", where
  they live now, ages, or counts such as "over 200 titles". Name the
  country and nothing closer: "British" or "based in the UK", never "based in Leeds" or "Texas-based".
- **No promotion:** no "bestselling", "award-winning", "acclaimed", "beloved", "renowned", "talented", "versatile".
- **Living people's privacy:** a birth year only (never the full date), and only from Wikipedia, Wikidata or their own
  site. Nothing about health, religion, politics, sexuality, ethnicity, family, relationships, money, legal
  trouble or home town, unless their books are about it.
- **Pen names:** give a second name only when their own site or profile, their publisher or Wikipedia states the link.
  If you worked it out yourself, or a third party says so, leave it out and do not cite the page with the
  other name.
- **Pronouns** as the page uses them; if it uses none, write around it or use "they".
- **Plain text** in English, third person, on one line: no links, quotes, markup or em dashes. The dash between two
  life years is an en dash (–).
- **Books:** no spoilers. Use the usual English title, or the original when there is no English edition.
- **The right person:** the page must connect them to their audiobook work. If you are not sure this is the person in
  our catalogue, write nothing. No description is better than a wrong one.

## Where to put it

One file per person, `<slug>.json`, in the folder you were given for descriptions:

    {"id": "<slug>", "status": "ok", "description": "<the text>", "source_url": "<the page most facts came from>"}

When you cannot write one, still save the file, so it is not tried again:

    {"id": "<slug>", "status": "none", "description": "", "source_url": "", "reason": "<short reason>"}

`<slug>` is the person's id in the catalogue, the same one the portrait uses. `source_url` must be a page
you actually read, about this person. Read the text once more against that page before saving, and check every fact.

Stop there: do not write to audiosilo-meta yourself. A maintainer checks the files and adds them, following "Writing
them along with the portraits" in the guide.
