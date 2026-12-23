"""Each person's roles and up to 8 catalogue titles, for the writer to check it has the right person.

usage: context.py REPO_ROOT pages.json OUT.json
"""
import collections, glob, json, sys
root,pages_path,out_path=sys.argv[1:4]
people=json.load(open(pages_path))
authored=collections.defaultdict(dict)                       # id -> {title: number of recordings}
narrated=collections.defaultdict(dict)
genres=collections.defaultdict(collections.Counter)
def works(x):
    """Every work record inside a pack, however deep."""
    if not isinstance(x,dict): return
    if 'title' in x and 'authors' in x: yield x
    else:
        for v in x.values(): yield from works(v)
for f in glob.glob(root+'/data/works/**/*.json',recursive=True):
    for w in works(json.load(open(f))):
        recordings=(w.get('recordings') or {}).values()
        for a in w['authors']:
            if a in people:
                authored[a][w['title']]=len(recordings)
                genres[a].update(w.get('genres') or [])
        for r in recordings:
            for n in r.get('narrators') or []:
                if n in people:
                    narrated[n][w['title']]=1
                    genres[n].update(w.get('genres') or [])
def top(titles): return [t for t,_ in sorted(titles.items(),key=lambda k:(-k[1],k[0]))[:8]]
json.dump({i:{
    'name':p['name'],
    'authored':top(authored[i]),'narrated':top(narrated[i]),
    'authored_total':len(authored[i]),'narrated_total':len(narrated[i]),
    'genres':[g for g,_ in genres[i].most_common(5)],
} for i,p in people.items()},open(out_path,'w'),ensure_ascii=False)
