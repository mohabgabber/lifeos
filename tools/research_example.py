"""Rebuild the fictional offline Research fixtures and package schemas."""
from hashlib import sha256
from json import dumps
from pathlib import Path
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED
import re

root = Path(__file__).resolve().parent.parent
out = root / 'backend' / 'contracts' / 'research'
out.mkdir(parents=True, exist_ok=True)
kinds = dict(documents='Document', authors='Author', passages='Passage', claims='Claim',
             terms='Term', references='Reference', edges='Edge', exhibits='Exhibit')
schema = 'https://json-schema.org/draft/2020-12/schema'


def schemas():
    src = (root / 'backend' / 'research' / 'research_types.go').read_text()
    types = {'string': {'type':'string'}, 'int': {'type':'integer'},
             'float64': {'type':'number'}, 'bool': {'type':'boolean'}}
    def obj(fields, required=()):
        return {'type':'object','properties':fields, 'additionalProperties':False, 'required':list(required)}
    def array(t):
        return {'type':'array','items':t}
    for name in ['Study',*kinds.values()]:
        # Public and package-local Go type names share a wire schema.
        match = re.search(r'type [Rr]esearch'+name+r' struct\s*\{([^}]+)\}', src)
        if not match:
            raise ValueError(f'Missing research struct for {name}')
        block = match.group(1)
        fields = {}
        for val, key in re.findall(r'\w+\s+(\S+)\s+'+chr(96)+r'json:"(\w+)"',block):
            fields[key] = array(types[val[2:]]) if val.startswith('[]') else types[val]
        if not fields:
            raise ValueError(name)
        for key in ['id','source','anchor','from','to']:
            if key in fields:
                fields[key] = {'type':'string','pattern':'^[a-zA-Z0-9_-]{1,80}$'}
        for key in ['authors','anchors','terms']:
            if key in fields:
                fields[key] = array({'type':'string','pattern':'^[a-zA-Z0-9_-]{1,80}$'})
        if name=='Claim':
            fields['status']={'enum':['supports','contradicts','qualifies','cites']}
            fields['provenance']={'enum':['reported','synthesis','illustration']}
        if name=='Exhibit':
            fields['kind']={'enum':['figure','equation','table']}
        if name=='Document':
            fields['path']={'type':'string','pattern':r'^sources/[a-zA-Z0-9_-]{1,100}\.(pdf|txt)$'}
        if 'page' in fields: fields['page']={'type':'integer','minimum':1,'maximum':10000}
        required = [k for k in fields if k in {'id','source','title','path','anchor','anchors','name','status','provenance','section','page','kind','citation','from','to','relation'}]
        if name in {'Claim','Passage'}: required.append('text')
        if name=='Claim': required.append('rationale')
        types['research'+name] = types['Research'+name] = obj(fields,required)
    types['manifest'] = obj({
      'schema':{'const':'lifeos.research/1'},'title':types['string'],'package_id':{'type':'string','pattern':'^[a-zA-Z0-9_-]{1,80}$'},
      'revision':{'type':'integer','minimum':1,'maximum':100000000},'locale':types['string'],
      'files':array(obj({'path':types['string'],'bytes':{'type':'integer','minimum':0},
        'sha256':{'type':'string','pattern':'^[a-f0-9]{64}$'}},['path','bytes','sha256'])),
      'counts':obj({k:{'type':'integer','minimum':0} for k in kinds},kinds),
      'preparation':obj({'mode':types['string'],'review':types['string'],'report':types['string'],'failures':array(types['string'])})
    },['schema','title','package_id','revision','locale','files','counts','preparation'])
    for k, t in {**{k:'research'+v for k,v in kinds.items()}, 'manifest':'manifest'}.items():
        (out/(k+'.schema.json')).write_text(dumps({'$schema':schema,**types[t]},indent=2)+'\n',encoding='utf8')


def pdf(text):
    objects = ['<< /Type /Catalog /Pages 2 0 R >>',
               '<< /Type /Pages /Count 2 /Kids [3 0 R 4 0 R] >>']
    for i in [6,7]:
        objects.append('<< /Type /Page /Parent 2 0 R /MediaBox [0 0 640 810] /Resources << /Font << /F1 5 0 R >> >> /Contents %d 0 R >>'%i)
    objects.append('<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>')
    for line in ['Illustrative source  /  Fictional paper',text]:
        stream = 'BT /F1 12 Tf 32 690 Td ('+line+') Tj ET\n'
        objects.append('<< /Length %d >>\nstream\n%sendstream'%(len(stream),stream))
    body = '%PDF-1.4\n'
    offsets = []
    for n,item in enumerate(objects,1):
        offsets.append(len(body))
        body += '%d 0 obj\n%s\nendobj\n'%(n,item)
    pos = len(body)
    body += 'xref\n0 8\n0000000000 65535 f \n'+''.join('%010d 00000 n \n'%o for o in offsets)
    return (body+'trailer\n<< /Size 8 /Root 1 0 R >>\nstartxref\n'+str(pos)+'\n%%EOF\n').encode()


def archive(name, revision=1, total=2, corrupt=False, reuse=False):
    files={}
    records={k:[] for k in kinds}
    for i in range(1,total+1):
        key = 'paper'+str(i)
        title = ['Shade and the courtyard','Revisiting the shade trial'][i-1] if i<=2 else 'Observation '+str(i)
        positive = i%2==1
        result = 'lower' if positive else 'higher'
        sentence='Fictional test %d. The ZQTI was %s under shade.'%(i,result)
        if i==1 and (revision==2 or reuse): sentence+=' Revised table.'
        path='sources/'+key+('.pdf' if i in [1,100] else '.txt')
        raw = pdf(sentence) if i==1 else ('Illustrative source\f'+sentence).encode()
        if i==99: raw=files['sources/paper2.txt']
        if i==100: raw=b'%PDF-truncated'
        files[path]=raw
        records['authors'].append(dict(id='a'+str(i),name=['M. Vale','R. Cloud'][i%2],affiliation='Example Workshop'))
        doc = dict(id=key,title=title,path=path,authors=['a'+str(i)],language='en',year=2019+i%6,
              labels=['i'] if i==98 else ['i','1'],publication='Fictional Methods',type='Illustration',topics=['Shade','Design'],
              analysis=dict(overview='A made-up trial for exploring conflicting evidence.',technical='Compare the index across two layouts.',
              method='Paired plots' if positive else 'Field survey',sample='Two practice plots',results=sentence,limitations='Synthetic observations only.',
              questions='Does orientation explain the difference?',language='en'))
        records['documents'].append(doc)
        anchor='p'+str(i)
        records['passages'].append(dict(id=anchor,source=key,page=2,section='Results',text=sentence,ocr=i==97))
        records['claims'].append(dict(id='c'+str(i),source=key,text='Shade produced a '+result+' index in this example.',
            provenance='illustration',language='en',status='supports' if positive else 'contradicts',terms=['t1'] if i<=2 else [],
            anchors=[anchor],review='Example only',rationale='The report compares two plots. The trial is hypothetical.'))
    records['terms']=[dict(id='t1',name='Zenith Quadrant Thermal Index',aliases=['ZQTI','مؤشر حرارة الربع'],simple='A fictional score for comparing shade.',
      technical='A unitless ratio used as a software example.',language='en',anchors=['p1','p2'])]
    records['references']=[dict(id='r1',source='paper2',target='paper1',citation='Shade and the courtyard'),
                            dict(id='r2',source='paper1',citation='The unavailable field register')]
    records['exhibits']=[dict(id='eq1',kind='equation',title='Illustrative index',source='paper1',anchor='p1',
      latex=r'Z = \frac{a}{b}',text='For two example readings, divide a by b.',units='Unitless',variables='a, b are test readings',example=True)]
    records['edges']=[dict(id='e1',relation='contradicts',rationale='Opposite directions in the examples',**{'from':'c2','to':'c1'})]
    for k,rows in records.items():
        files['records/'+k+'.jsonl']=''.join(dumps(row,ensure_ascii=False)+'\n' for row in rows).encode()
    m=dict(schema='lifeos.research/1',package_id='practice-'+str(total),title='Shade studies · fictional examples',revision=revision,locale='en',
        files=[dict(path=k,sha256=sha256(v).hexdigest(),bytes=len(v)) for k,v in files.items()],
        counts={k:len(v) for k,v in records.items()},preparation=dict(mode='external-batch',review='pending',report='Synthetic examples. No real-world findings.',failures=[]))
    if corrupt: m['files'][0]['sha256']='0'*64
    with ZipFile(out/(name+'.lifeos-research'),'w') as z:
        for k,v in {'manifest.json':dumps(m).encode(),**files}.items():
            z.writestr(ZipInfo(k),v,compress_type=ZIP_DEFLATED)


if __name__=='__main__':
    schemas()
    archive('example')
    archive('revision-2',2)
    archive('hundred',total=100)
    archive('invalid-digest',corrupt=True)
    archive('reused-revision',reuse=True)
