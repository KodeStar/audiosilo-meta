"""Check every written description that ties a person's names together: is that link openly public?

usage: names.py DIR
Reads DIR/out, DIR/ev and DIR/pages.json, keeps its verdicts in DIR/pen.json (a checked id is skipped) and
prints the unclear ones. It calls `claude`, like write.py.
"""
import json,glob,sys,subprocess,os,tempfile,re,collections
from concurrent.futures import ThreadPoolExecutor
D=sys.argv[1];os.environ['DISABLE_PROMPT_CACHING']='1';T=tempfile.mkdtemp()
pg=json.load(open(D+'/pages.json'))
seen=set(json.load(open(D+'/pen.json'))) if os.path.exists(D+'/pen.json') else set()
R=r"pen[- ]name|pseudonym|alias|real name|under the (?:name|names)\b|also known as|\b(?:writes?|written|wrote|writing|narrates?|narrated|narrating|records?|recorded|publish\w*|works?|released|books|titles|fiction|romance)(?: \w+){0,5} as [A-Z][\w.]+|\bas [A-Z][\w.]+ [A-Z][\w.]+,|\bis (?:a|the|one)\b[^.]{0,25} name\b|names? used by|name (?:that|under which)|(?:stage|professional|joint|collective|shared|performing) name|(?:also|later|earlier|previously) credited as|(?<!\()\bborn [A-Z][\w.]+ [A-Z]"
ok=[b for f in sorted(glob.glob(D+'/out/*.json')) if (b:=json.load(open(f)))['status']=='ok' and b['id'] not in seen and re.search(R,b['description'])]
P="""Each item is a published description that may tie a person's pen name or performing name to another of their names. Living people sometimes keep such a link private, so publishing it needs clear proof that it is already openly public.
For each decide: "none" (it does not tie two names of one person together); "open" (the `sources` or `identity` show the link stated in public by the person's own site, profile or publisher, or in Wikipedia, or the person has died); "unclear" (anything less, for example the researcher inferred it, matched faces, or the link comes from a fan or a third-party site).
Reply with only a JSON array, in order: {"id","verdict","why"(short)}

"""
def run(c):
    it=[{'id':b['id'],'description':b['description'],'source_url':b['source_url'],'identity':pg[b['id']].get('identity',''),'sources':json.load(open(f"{D}/ev/{b['id']}.json"))['sources']} for b in c]
    r=subprocess.run(['claude','-p','--model','claude-opus-5-6','--tools','','--setting-sources','','--strict-mcp-config','--no-session-persistence','--output-format','json','--system-prompt','You are a careful privacy reviewer. Reply only in the format asked for.'],input=P+json.dumps(it,ensure_ascii=False),capture_output=True,text=True,cwd=T,timeout=600)
    j=json.loads(r.stdout);t=j['result'];return json.JSONDecoder().raw_decode(t,re.search(r'\[\s*\{',t).start())[0],j['total_cost_usd']
print('to check',len(ok))
with ThreadPoolExecutor(6) as ex: Z=list(ex.map(run,[ok[k:k+20] for k in range(0,len(ok),20)]))
A=[x for r,_ in Z for x in r];old=json.load(open(D+'/pen.json')) if seen else {}
old.update({x['id']:x for x in A});json.dump(old,open(D+'/pen.json','w'),ensure_ascii=False)
print(collections.Counter(x['verdict'] for x in A),round(sum(c for _,c in Z),2),'answered',len(A))
by={b['id']:b for b in ok}
for x in A:
    if x['verdict']=='unclear': print('*',x['id'],by.get(x['id'],{}).get('description','')[:260],'\n   ->',x['why'])
