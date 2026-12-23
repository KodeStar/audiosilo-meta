"""Compare life years in the written descriptions with Wikidata.

usage: dates.py DIR   (reads DIR/pages.json, DIR/ev, DIR/out; writes DIR/dates.json {id: {born, died, qid}})
Prints everyone Wikidata says has died whose text does not say so with that year, and every year that differs.
A person is found by the Wikipedia page among their sources, or else by the Wikidata id in pages.json; one with
neither is not checked. A person with no ev file is looked up by their text's source_url.
"""
import collections, glob, json, os, re, sys
from urllib.parse import unquote
from evidence import api, chunks
def ask(host,want,**q):
    r=api(host,**q)
    if want not in r: sys.exit(f'{host} refused the request: {json.dumps(r.get("error",r))[:300]}')   # one bad id refuses all 50
    return r[want]
def claims(e,prop): return [c['mainsnak'] for c in (e.get('claims') or {}).get(prop,[]) if c.get('rank')!='deprecated' and c['mainsnak']['snaktype']!='novalue']
def year(e,prop):
    return sorted({int(m[1]) for s in claims(e,prop) if (v:=s.get('datavalue',{}).get('value')) and v['precision']>=9 and (m:=re.match(r'\+0*(\d+)-',v['time']))})
def main():
    D=sys.argv[1]; pages=json.load(open(D+'/pages.json')); who=collections.defaultdict(list); wiki=collections.defaultdict(dict); text={}
    for f in glob.glob(D+'/out/*.json'):
        b=json.load(open(f))
        if b['status']!='ok': continue
        i=b['id']; text[i]=b['description']; ev=f'{D}/ev/{i}.json'
        src=json.load(open(ev))['sources'] if os.path.exists(ev) else [{'url':b['source_url']}]
        w=[m for s in src if (m:=re.match(r'https?://(\w+)\.(?:m\.)?wikipedia\.org/wiki/([^#?]+)',s['url']))]
        if w: wiki[w[0][1]][i]=unquote(w[0][2]).replace('_',' ')
    item={}
    for l,p in wiki.items():
        for c in chunks(sorted(set(p.values())),50):
            r=ask(f'{l}.wikipedia.org','query',action='query',prop='pageprops',ppprop='wikibase_item',redirects=1,titles='|'.join(c))
            to={m['from']:m['to'] for k in('normalized','redirects') for m in r.get(k,[])}
            got={x['title']:x.get('pageprops',{}).get('wikibase_item') for x in r.get('pages',[])}
            for i,t in p.items():
                t=to.get(t,t); t=to.get(t,t)
                if got.get(t): item[i]=got[t]
    for i in text:
        q=item.get(i) or next(iter(pages.get(i,{}).get('q',[])),None)
        if q: who[q].append(i)
    out={}; gone=set()
    for c in chunks(list(who),50):
        for x,e in ask('www.wikidata.org','entities',action='wbgetentities',ids='|'.join(c),props='claims').items():
            if 'missing' in e: continue
            for i in who.get(x,[]):
                out[i]={'qid':x,'born':year(e,'P569'),'died':year(e,'P570')}
                if claims(e,'P570'): gone.add(i)                # also a death with no known year
    json.dump(out,open(D+'/dates.json','w'))
    dead=[];diff=[]
    for i,d in out.items():
        t=text[i]; said=re.search(r'\bdied\b|\([^)]*\d[^)]*[–-][^)]*\d[^)]*\)',t)   # "died 1631", "(c. 1494–1536)"
        if i in gone and (not said or d['died'] and not any(str(y) in t for y in d['died'])): dead.append(i)
        m=re.search(r'\bborn (?:in )?(\d{3,4})\b|\((\d{3,4})[–-](\d{3,4})\)',t)
        if m and d['born'] and int(m[1] or m[2]) not in d['born']: diff.append((i,'born',m[1] or m[2],d['born']))
        if m and m[3] and d['died'] and int(m[3]) not in d['died']: diff.append((i,'died',m[3],d['died']))
        if m and m[2] and i not in gone: diff.append((i,'text says died, wikidata does not',m[3],[]))
    print('checked',len(out),'of',len(text),'| died, not in the text:',len(dead),'| years differ:',len(diff))
    for i in dead: print('DEAD',i,out[i]['born'],out[i]['died'],'|',text[i][:90])
    for x in diff: print('DIFF',*x)
main()
