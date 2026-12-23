"""usage: context.py DATA_ROOT pages.json OUT.json  - each person's roles and up to 8 catalogue titles."""
import json,glob,sys,collections
S,PG,O=sys.argv[1:4]; P=json.load(open(PG))
A=collections.defaultdict(dict);N=collections.defaultdict(dict);G=collections.defaultdict(collections.Counter)
def walk(x):
    if isinstance(x,dict):
        if 'title' in x and 'authors' in x: yield x
        else:
            for v in x.values(): yield from walk(v)
    elif isinstance(x,list):
        for v in x: yield from walk(v)
for f in glob.glob(S+'/data/works/**/*.json',recursive=True):
    for w in walk(json.load(open(f))):
        rs=w.get('recordings') or {}; rs=list(rs.values()) if isinstance(rs,dict) else rs
        for a in w['authors']:
            if a in P: A[a][w['title']]=len(rs); G[a].update(w.get('genres') or [])
        for r in rs:
            for n in r.get('narrators') or []:
                if n in P: N[n][w['title']]=1; G[n].update(w.get('genres') or [])
def top(d): return [t for t,_ in sorted(d.items(),key=lambda k:(-k[1],k[0]))[:8]]
json.dump({i:{'name':P[i]['name'],'authored':top(A[i]),'narrated':top(N[i]),'authored_total':len(A[i]),'narrated_total':len(N[i]),'genres':[g for g,_ in G[i].most_common(5)]} for i in P},open(O,'w'),ensure_ascii=False)
