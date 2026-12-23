"""Compare life years in the written descriptions with Wikidata.

usage: dates.py DIR   (reads DIR/pages.json, DIR/ev, DIR/out; writes DIR/dates.json {id: {born, died, qid}})
Prints everyone Wikidata says has died whose text does not give the death year, and every year that differs.
"""
import collections, glob, json, os, re, sys
from urllib.parse import unquote
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from evidence import api, chunks
def year(e, prop):
    ys={int(m[1]) for c in e.get('claims',{}).get(prop,[]) if c.get('rank')!='deprecated'
        and (v:=c['mainsnak'].get('datavalue',{}).get('value')) and v['precision']>=9 and (m:=re.match(r'\+0*(\d+)-',v['time']))}
    return sorted(ys)
def main():
    D=sys.argv[1]; pages=json.load(open(D+'/pages.json')); q={}; wiki=collections.defaultdict(dict); text={}
    for f in glob.glob(D+'/out/*.json'):
        b=json.load(open(f))
        if b['status']!='ok': continue
        i=b['id']; text[i]=b['description']
        w=[m for s in json.load(open(f'{D}/ev/{i}.json'))['sources'] if (m:=re.match(r'https://(\w\w)\.wikipedia\.org/wiki/(.+)',s['url']))]
        if w: wiki[w[0][1]][i]=unquote(w[0][2]).replace('_',' ')
        elif pages[i]['q']: q[i]=pages[i]['q'][0]
    for l,p in wiki.items():
        for c in chunks(sorted(set(p.values())),50):
            r=api(f'{l}.wikipedia.org',action='query',prop='pageprops',ppprop='wikibase_item',titles='|'.join(c))
            item={x['title']:x.get('pageprops',{}).get('wikibase_item') for x in r.get('query',{}).get('pages',[])}
            for i,t in p.items():
                if item.get(t): q[i]=item[t]
    out={}; who=collections.defaultdict(list)
    for i,x in q.items(): who[x].append(i)
    for c in chunks(list(who),50):
        for x,e in api('www.wikidata.org',action='wbgetentities',ids='|'.join(c),props='claims').get('entities',{}).items():
            for i in who.get(x,[]): out[i]={'qid':x,'born':year(e,'P569'),'died':year(e,'P570')}
    json.dump(out,open(D+'/dates.json','w'))
    dead=[];diff=[]
    for i,d in out.items():
        t=text[i]; ys=[int(y) for y in re.findall(r'\d{3,4}',(re.search(r'\(([^)]*\d{3,4}[^)]*)\)',t) or [''])[0])]
        if d['died'] and not any(str(y) in t for y in d['died']): dead.append(i)
        m=re.search(r'\(born (\d{3,4})\)|\((\d{3,4})[–-](\d{3,4})\)',t)
        if m and d['born'] and int(m[1] or m[2]) not in d['born']: diff.append((i,'born',m[1] or m[2],d['born']))
        if m and m[3] and d['died'] and int(m[3]) not in d['died']: diff.append((i,'died',m[3],d['died']))
        if m and m[2] and not d['died']: diff.append((i,'text says died, wikidata does not',m[3],[]))
    print('checked',len(out),'| died, not in the text:',len(dead),'| years differ:',len(diff))
    for i in dead: print('DEAD',i,out[i]['born'],out[i]['died'],'|',text[i][:90])
    for x in diff: print('DIFF',*x)
main()
