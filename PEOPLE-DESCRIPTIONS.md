# Writing a person's description

A person record may carry a `description`: one short paragraph saying who an author or narrator is.
The person page on meta.audiosilo.app shows it, and so do the AudioSilo player and admin console
when somebody opens that author or narrator. This page is the rule for what it says and how to
write one, for the people already in the catalogue and for each new one.

It answers one question: **"who is this, and is it the person I think it is?"** It is not a
biography, a review or a list of credits. The page around it already shows the person's name,
portrait and books.

## The framework

Two sentences, three at most. **25 to 50 words, and never more than 350 characters.**

| Part | What it says | Needed? |
|---|---|---|
| **1. Who** | Name, birth year or life years, nationality or the country they are based in, and what they do | Always the name and what they do; the rest when the source states it |
| **2. Work** | What they write or narrate: the genre, and one or two named books or series | Always for an author; for a narrator, the kind of books or a named title when the source gives one |
| **3. One more fact** | The single most useful lasting fact: another career, training, a named award with its year, or a pen name they use openly | Only when there is a good one |

Shapes to follow:

> **Author:** *Name* (born *year*) is a *nationality* *author of genre*. *They* wrote *Series* and *Book*. *One more fact.*
>
> **Narrator:** *Name* is a *nationality or base* *narrator and other role*. *They* have narrated *kind of book*, including *Title*. *One more fact.*
>
> **Someone who has died:** *Name* (*year*–*year*) was ...

The description always **starts with the person's name**, spelled as on the record. When the source is thin, one sentence is a good description. Leave a part out rather than guess it
or pad it.

## Write what will still be true in ten years

Nobody will come back to each of these every year, so a description says only things that do not
go out of date.

| Do not write | Because | Write instead |
|---|---|---|
| "best known for ..." | It changes, and it is an opinion | "wrote the Earthsea books" |
| "currently", "now", "recently", "upcoming", "latest" | Out of date within months | Leave it out, or give the year |
| "has narrated over 200 audiobooks" | The number grows, and the page shows the books | "narrates crime and history" |
| Age, "for 20 years" | Changes every year | The year: "since 2005" |
| "lives in Leeds with two cats", "a Texas-based narrator" | Changes, and is private | The country and nothing closer: "British", "based in the UK", "a US-based narrator" |
| "bestselling", "award-winning", "acclaimed", "beloved" | Promotion, not fact | Name the award and year, or leave it out |

## Rules

1. **Every fact comes from a source page about this person.** Never from memory, and never from
   how a name looks. If two pages disagree, leave that fact out.
2. **Be sure it is the same person.** The page must connect them to their audiobook work. Many people
   share a name; when unsure, write nothing. A missing description is fine, a wrong one is not.
3. **Your own words.** The record is CC0. Take the facts, close the page, then write. Never copy or lightly
   reword a sentence from a publisher, retailer, agency, Wikipedia or the person's own site.
4. **Living people's privacy.** Give a birth *year* only, and only when Wikipedia, Wikidata or the person's
   own site states it. Never write about health, religion, politics, sexuality, ethnicity, family,
   relationships, money, legal trouble, home town, or the city, state or region they live in, unless it is the subject of their books.
5. **Pen names.** Link a pen name to another name only when the person does so publicly themselves. That
   includes the source: do not cite a page under the other name unless the page itself says both.
   Their own site or profile, their publisher or Wikipedia counts; a third-party page or your own deduction
   does not.
6. **Pronouns** as the source uses them. When it uses none, write the sentence without one or use "they".
7. **Plain text**, in English, third person. No links, quotes, markup, line breaks or em dashes. The
   dash between two life years is an en dash.
8. **Check whether they have died.** Many author pages are never updated. If they have, write in the past tense and
   give both life years, or neither when the source lacks one.
9. **No spoilers** for any book named.
10. **Name books by their usual English title**, or the original when there is no English edition.


## Adding descriptions for new people

Do this after a batch of portraits lands (`cmd/metaportraits`), or whenever people have been
added (then with `--all` in step 1). It needs Go, Python 3, `curl`, `jq` and a signed-in `claude` command. Run everything from the
repository root, and keep the working files outside it:

```sh
DIR=~/people-descriptions/2027-01   # any new, empty directory
mkdir -p "$DIR"
```

**1. List** the people who have a portrait and no description. `--all` lists everyone without one.

```sh
go run ./cmd/metapersondesc list --out "$DIR/pages.json"
```

Each person in `pages.json` has a `name`, `q` (Wikidata ids, filled in when the record states one),
`pages` (URLs) and `identity`. Add what you already know: the page that tied the portrait to this
person goes in `pages`, and how it does so goes in `identity` ("her own site; lists the audiobooks she
narrated"). Anyone whose id and pages give no text is looked up on Wikipedia by name alone, which finds
fewer people and more namesakes. Running `list` again replaces the file, and what you added with it.

**2. Gather** the text of those pages, then each person's roles and titles from the catalogue. Both can be
run again; the first one skips people it already has a source for.

```sh
python3 scripts/people-descriptions/evidence.py "$DIR/pages.json" "$DIR/ev"
python3 scripts/people-descriptions/context.py . "$DIR/pages.json" "$DIR/context.json"
```

**3. Write.** This calls `claude`, so it spends the allowance of whoever runs it: try 20 people
first. The writer is given the rules above and not this section, which is what the `sed` line is for.

```sh
sed '/^## Adding descriptions for new people/,$d' PEOPLE-DESCRIPTIONS.md > "$DIR/guide.md"
jq -r 'keys[]' "$DIR/pages.json" > "$DIR/ids.txt"
head -20 "$DIR/ids.txt" > "$DIR/first.txt"
python3 scripts/people-descriptions/write.py "$DIR" "$DIR/guide.md" "$DIR/first.txt"
python3 scripts/people-descriptions/write.py "$DIR" "$DIR/guide.md" "$DIR/ids.txt"
```

Each draft is checked by a program and then by a second call that sees only the sources. The result is
`$DIR/out/<id>.json` with a `status`: `ok`, `none` (the sources do not say who this is) or `failed`
(no draft passed). A person with a result is skipped on the next run, so delete the file to try again.

**4. Check the pen names.** This looks at every text that gives a second name for somebody and lists those whose
sources do not show the link is openly public (rule 5). Have each one written again without the other name, or
delete it.

```sh
python3 scripts/people-descriptions/names.py "$DIR"
```

To have a text written again, move its file out of `out/`, put
`{"<id>": {"draft": "<the text>", "problems": ["do not mention the other name"]}}` in `$DIR/redo.json`, and run
`write.py` again.

**5. Check for deaths and namesakes.** A text can match its source and still be wrong, because the page is old or
is about somebody else of that name. `dates.py` compares life years with Wikidata. `known.py` asks `claude` what it
knows of each person, so it spends the allowance too.

```sh
python3 scripts/people-descriptions/dates.py "$DIR"
python3 scripts/people-descriptions/known.py "$DIR"
```

Confirm each lead against a page before acting on it. Then open the person's `$DIR/ev/<id>.json`, add that page to
`sources` as `{"url": "...", "text": "<its text>"}`, take out any page about somebody else, and have the text written
again as in step 4. When sources disagree on a birth year, leave it out. A catalogue record that mixes two people gets
no description until it is split.

**6. Read a sample** of at least 30, with each source page open, and check every fact against it.

```sh
grep -rl '"status": *"ok"' "$DIR/out" | sort -R | head -30 | while read -r f; do
  jq -r '"\(.id)\n  \(.description)\n  \(.source_url)\n"' "$f"
done
```

One wrong fact or wrong person means reading the whole batch, not only fixing that one. Correct a text in its
file, or delete the file to leave that person out.

**7. Apply**, about 100 people at a time so each pull request can be read. (The maintainer's own batches written along
with portraits may hold up to 1000, as drafts: see [GOVERNANCE.md](GOVERNANCE.md), "The steward".) Look at the dry run first.

```sh
git fetch origin
git switch -c people-descriptions-2027-01-1 origin/main   # a new name for each batch: -2, -3 and so on
go run ./cmd/metapersondesc apply --from "$DIR/out" --limit-people 100 --dry-run
go run ./cmd/metapersondesc apply --from "$DIR/out" --limit-people 100
```

It takes only `ok` results, for people who exist (a retired id goes to the record it redirects to), and
adds the source page to the record's `sources`. A person who already has a description keeps it, unless you
pass `--replace`. What it skips, it lists with the reason.

**8. Open the pull request.**

```sh
go run ./cmd/metafmt --check --profile core
go run ./cmd/metacheck --profile core
git add data/people
git commit -m "Describe 100 people"
git push -u origin HEAD
gh pr create --fill
```

Repeat steps 7 and 8 for the next 100 once that pull request has merged. Started any earlier, the new branch
does not have those descriptions yet and would apply the same people again.

## Writing them along with the portraits

Whoever makes a portrait has already found this person's page and confirmed who they are, which is most of the work.
[scripts/people-descriptions/portrait-agent-prompt.md](scripts/people-descriptions/portrait-agent-prompt.md) is a prompt
to give an agent that makes portraits, so that it writes the description at the same time, in the format step 7
applies. Give the agent the person's name and id (slug) as our record has them, some of their titles, and the folder
to write to.

Steps 5 to 8 still follow. They read a `$DIR` like the one above, so make one from the agent's files first:

```sh
DIR=~/people-descriptions/2027-01-portraits   # any new, empty directory
TEXTS=~/portraits/descriptions                # where the agent wrote its <id>.json files
mkdir -p "$DIR"
cp -R "$TEXTS" "$DIR/out"
go run ./cmd/metapersondesc list --all --out "$DIR/pages.json"
python3 scripts/people-descriptions/context.py . "$DIR/pages.json" "$DIR/context.json"
```

There are no `ev` files here, so `write.py` cannot write a text again: where step 5 asks for that, correct the text and
its `source_url` in `$DIR/out/<id>.json` yourself, or delete the file.

## Writing one by hand

For one person, follow the rules above and use either route.

**The issue form.** Open the person's page on [meta.audiosilo.app](https://meta.audiosilo.app) and choose
"Report a problem with this person", or open the
[Correct data form](https://github.com/KodeStar/audiosilo-meta/issues/new?template=correct-data.yml). Fill in:

| Field | Value |
|---|---|
| Record | The person's page URL |
| Field | `description` |
| Current value | `missing`, or the text there now |
| Corrected value | Your description, on one line |
| Evidence / source | The URL of the page your facts came from |

The intake bot sets the description, records your evidence as its source and opens the pull request. If the text
breaks a mechanical rule, it answers on the issue with the reason.

**A pull request.** Add `description` to the person's entry in `data/people/`, and the page to `sources`:

```json
"description": "Ann Example (born 1970) is a British author of crime fiction. She wrote the Salt Row series.",
"sources": [
  { "imported_at": "2027-01-15", "ref": "https://example.com/about", "type": "user" }
]
```

Keep the sources that are already there. Then run `go run ./cmd/metafmt --write --profile core` and
`go run ./cmd/metacheck --profile core`.

`metacheck` holds every description to 30 to 350 characters on one line, with no URL, no markup and no space
around it. It cannot tell whether a description is true: that is for the person writing it and the one
reviewing it.
