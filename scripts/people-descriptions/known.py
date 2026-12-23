"""Second opinion: ask what a source-only check cannot see (somebody who has died, a namesake, a plain error).

usage: known.py DIR
Reads DIR/out and DIR/context.json, writes DIR/known.json [{id, kind, note}] and prints it. It calls `claude`. Its notes
are leads from a model's memory: confirm each against a source before a text is changed. When some people could not be
checked it lists them as LOST and exits 1: run it again.
"""
import json,glob,sys,subprocess,os,tempfile,re,collections
from concurrent.futures import ThreadPoolExecutor
D=sys.argv[1];os.environ['DISABLE_PROMPT_CACHING']='1';T=tempfile.mkdtemp();ctx=json.load(open(D+'/context.json'))
ok=[b for f in sorted(glob.glob(D+'/out/*.json')) if (b:=json.load(open(f)))['status']=='ok']
P="""These are descriptions of authors and audiobook narrators, each written from one web page. Use your own knowledge to find what that page could not show. Report ONLY people you recognise with confidence, for these problems:
- "dead": the text says or implies the person is alive ("is", "writes", one birth year) but you are confident they have died. Give the years if you are sure of them.
- "wrong": a stated fact you are confident is false, or the text describes a different person of the same name than the one who wrote or narrated `titles`.
Most entries are fine, and many people will be unknown to you: say nothing about those. Never guess. Events after your training are not errors.
Reply with only a JSON array of the problems, [] when there are none: {"id","kind","note"(short)}

"""
def run(c):
    it=[{'id':b['id'],'text':b['description'],'titles':((x:=ctx.get(b['id'],{})).get('authored') or x.get('narrated') or [])[:3]} for b in c]
    for _ in range(3):
        try:
            r=subprocess.run(['claude','-p','--model','claude-opus-5-6','--tools','','--setting-sources','','--strict-mcp-config','--no-session-persistence','--output-format','json','--system-prompt','You are a careful fact checker. Reply only in the format asked for.'],input=P+json.dumps(it,ensure_ascii=False),capture_output=True,text=True,cwd=T,timeout=600)
            j=json.loads(r.stdout or 'null') or {'is_error':1,'result':r.stderr};t=j['result']
            if j.get('is_error'): raise RuntimeError(t)
            return [{'id':x['id'],'kind':x['kind'],'note':x.get('note','')} for x in json.JSONDecoder().raw_decode(t,re.search(r'\[\s*[\]{]',t).start())[0]],j.get('total_cost_usd',0),0
        except Exception as e: err=str(e)[:200]
    print('LOST',*(b['id'] for b in c),'|',err,flush=True);return [],0,len(c)
with ThreadPoolExecutor(8) as ex: Z=list(ex.map(run,[ok[k:k+60] for k in range(0,len(ok),60)]))
A=[x for r,_,_ in Z for x in r];lost=sum(n for _,_,n in Z);json.dump(A,open(D+'/known.json','w'),ensure_ascii=False,indent=1)
print('checked',len(ok)-lost,'of',len(ok),collections.Counter(x['kind'] for x in A),'cost',round(sum(c for _,c,_ in Z),2))
for x in A: print(x['kind'],x['id'],'|',x['note'])
if lost: sys.exit(f'{lost} people were not checked: run known.py again')
