"""Gather each person's source text: the pages already tied to them, as plain text.

usage: evidence.py pages.json OUTDIR [ids-file]
pages.json: {id: {name, q: [wikidata ids], pages: [urls]}}.
Writes OUTDIR/<id>.json: {id, name, sources:[{url, text}], failed:[urls]}. Rerunnable: a person with a
source is skipped, one without is tried again. Pages are data: only their text is kept.
"""
import collections, json, os, re, subprocess, sys, threading, time, unicodedata
from concurrent.futures import ThreadPoolExecutor
from html.parser import HTMLParser
from urllib.parse import quote, unquote, urljoin, urlparse
UA='PeopleDescriptionsBot/1.0'; MAX=3000
SKIP=('instagram.','facebook.','twitter.','//x.com','tiktok.','youtube.','amazon.','goodreads.','linkedin.','imdb.','wikimedia.org','wikipedia.org','wikidata.org')
LOCK=collections.defaultdict(threading.Lock)
def get(u, delay=.4, tries=2):
    for n in range(tries):
        with LOCK[urlparse(u).netloc]:                       # one request at a time per host
            time.sleep(delay)
            r=subprocess.run(['curl','-sSL','--compressed','--connect-timeout','8','--max-time','20','--max-filesize','4000000','--proto','=http,https','-A',UA,'-w','\n%{http_code}','--',u],capture_output=True)
        body,_,code=r.stdout.decode('utf-8','replace').rpartition('\n')
        if r.returncode==0 and code=='200': return body
        if code not in('429','503','000'): return None
        time.sleep(4*(n+1))
    return None
def api(host,**q):
    b=get(f'https://{host}/w/api.php?format=json&formatversion=2&maxlag=5&'+'&'.join(f'{k}={quote(str(v))}' for k,v in q.items()),.3,6)
    if b is None: raise RuntimeError('wikimedia did not answer: '+host)
    return json.loads(b)
def chunks(l,n): return [l[i:i+n] for i in range(0,len(l),n)]
def intros(lang,titles):
    """{asked title: {url,text}} for each title with a real article."""
    out={}
    for c in chunks(sorted(set(titles)),20):
        q=api(f'{lang}.wikipedia.org',action='query',prop='extracts|pageprops',ppprop='disambiguation',explaintext=1,exintro=1,exlimit=20,redirects=1,titles='|'.join(c)).get('query',{})
        to={}
        for k in('normalized','redirects'):
            for m in q.get(k,[]): to[m['from']]=m['to']
        pg={p['title']:p for p in q.get('pages',[])}
        for t in c:
            e=to.get(t,t); e=to.get(e,e); p=pg.get(e)
            if p and len(p.get('extract') or '')>80 and 'pageprops' not in p:
                out[t]={'url':f'https://{lang}.wikipedia.org/wiki/'+quote(p['title'].replace(' ','_')),'text':p['extract'][:MAX]}
    return out
OFF=('script','style','nav','footer','svg','noscript','template')
class T(HTMLParser):
    def __init__(s): super().__init__(convert_charrefs=True); s.o=[]; s.k=0; s.links=[]; s.meta=[]
    def handle_starttag(s,t,a):
        a=dict(a)
        if t=='a' and a.get('href'): s.links.append(a['href'])
        if t=='meta' and (a.get('name') or a.get('property')) in('description','og:description') and a.get('content'): s.meta.append(a['content'])
        if t in OFF: s.k+=1
        elif t in('p','div','li','br','h1','h2','h3','section','td','article'): s.o.append('\n')
    def handle_endtag(s,t):
        if t in OFF and s.k: s.k-=1
    def handle_data(s,d):
        if not s.k: s.o.append(d)
def fold(x): return re.sub(r'[^a-z]','',unicodedata.normalize('NFKD',x).encode('ascii','ignore').decode().lower())
def text(h,name,own):
    p=T()
    try: p.feed(h)
    except Exception: pass
    ls=list(dict.fromkeys(re.sub(r'\s+',' ',l).strip() for l in p.meta+''.join(p.o).split('\n')))
    ls=[l for l in ls if len(l)>60]                          # prose, not menus
    if not own:
        last=name.split()[-1].lower(); keep=set()
        for i,l in enumerate(ls):
            if last in l.lower(): keep.update(range(i,min(i+4,len(ls))))
        ls=[ls[i] for i in sorted(keep)]
    return '\n'.join(ls)[:MAX],p.links
def site(i,d):
    src=[];bad=[]
    for p in d['pages'][:4]:
        if len(src)>=2 or not p.startswith('http') or any(s in p for s in SKIP): continue
        host=urlparse(p).netloc; own=len(fold(d['name'].split()[-1]))>2 and fold(d['name'].split()[-1]) in fold(host)
        h=get(p)
        if h is None: bad.append(p); continue
        t,links=text(h,d['name'],own); u=p
        if own:                                              # their own site: its about page says more
            for l in links:
                a=urljoin(p,l)
                if urlparse(a).netloc==host and a!=p and re.search(r'/(about|bio|biography|meet|vita|ueber|uber|profil)[^/]*/?$',urlparse(a).path,re.I):
                    if h2:=get(a):
                        t2,_=text(h2,d['name'],True)
                        if len(t2)>200: t,u=t2,a
                    break
        if len(t)>150: src.append({'url':u,'text':t})
    return i,src,bad
def main():
    pages=json.load(open(sys.argv[1]));out=sys.argv[2];os.makedirs(out,exist_ok=True)
    ids=open(sys.argv[3]).read().split() if len(sys.argv)>3 else list(pages)
    def have(i):
        try: return bool(json.load(open(f'{out}/{i}.json'))['sources'])
        except Exception: return False
    ids=[i for i in ids if i in pages and not have(i)]
    src=collections.defaultdict(list); bad={}
    want=collections.defaultdict(dict); LANG=('en','de','fr','es')
    qid={pages[i]['q'][0]:i for i in ids if pages[i]['q']}
    for i in ids:
        for p in pages[i]['pages']:
            m=re.match(r'https?://(en|de|fr|es)\.(?:m\.)?wikipedia\.org/wiki/([^#?]+)',p)
            if m: want[m[1]][i]=unquote(m[2]).replace('_',' ')
    for c in chunks([q for q,i in qid.items() if not any(i in w for w in want.values())],50):
        for q,e in api('www.wikidata.org',action='wbgetentities',ids='|'.join(c),props='sitelinks',sitefilter='|'.join(l+'wiki' for l in LANG)).get('entities',{}).items():
            s=e.get('sitelinks') or {}
            for l in LANG:
                if l+'wiki' in s and q in qid: want[l][qid[q]]=s[l+'wiki']['title']; break
    for l,w in want.items():
        got=intros(l,w.values())
        for i,t in w.items():
            if t in got: src[i].append(got[t])
    with ThreadPoolExecutor(32) as ex:
        for i,s,b in ex.map(lambda i: site(i,pages[i]),[i for i in ids if not src[i]]): src[i]+=s; bad[i]=b
    rest=[i for i in ids if not src[i]]                      # last resort; the writer and checker judge identity
    got=intros('en',[pages[i]['name'] for i in rest])
    for i in rest:
        if pages[i]['name'] in got: src[i].append(got[pages[i]['name']])
    for i in ids:
        json.dump({'id':i,'name':pages[i]['name'],'sources':src[i],'failed':bad.get(i,[])},open(f'{out}/{i}.json','w'),ensure_ascii=False)
    print('people',len(ids),'with a source',sum(bool(src[i]) for i in ids))
if __name__=='__main__': main()
