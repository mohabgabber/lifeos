"""Acquire and normalize the small Careers exercise pack. No credentials or live quotes."""
from __future__ import annotations
import argparse, csv, hashlib, io, json, math, sys, tempfile, zipfile
from datetime import datetime, UTC, timedelta
from pathlib import Path
from urllib.request import urlopen, Request
import duckdb

ROOT = Path(__file__).resolve().parent
DEST = ROOT.parents[1] / "web/src/careers/catalogSnapshot.ts"
COMMIT = 'ac496cb5b69be060c43a38f6336570c2dd87d1ad'
BTC = f'https://raw.githubusercontent.com/ff137/bitstamp-btcusd-minute-data/{COMMIT}/data/'
ECB = 'https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist.zip'
UST = 'https://home.treasury.gov/resource-center/data-chart-center/interest-rates/daily-treasury-rates.csv/2025/all?type=daily_treasury_yield_curve&field_tdr_date_value=2025&page&_format=csv'
CHUNKS = {6600000: ['2025-04-07'], 21100000: ['2025-10-01'], 21940000: ['2025-10-09','2025-10-10']}
BAR = BTC+'updates/btcusd_bitstamp_1min_latest.csv'
SOURCES = {f'r{k}.csv': (BAR, f'bytes={k}-{k+840000}') for k in CHUNKS}
SOURCES.update({'prov.csv': (BTC+'provenance/btcusd_bitstamp_1min.csv',None), 'ecb.zip':(ECB,None), 'ust.csv':(UST,None)})
BTC_CREDIT = 'Bitstamp BTC/USD minute data, github.com/ff137/bitstamp-btcusd-minute-data'
def digest(data):
    return hashlib.sha256(data).hexdigest()

def acquire(folder, renew):
    folder.mkdir(parents=True, exist_ok=True)
    manifest = ROOT/'manifest.json'
    old = json.loads(manifest.read_text())['inputs'] if manifest.exists() else {}
    inputs = {}
    for name,(url,section) in SOURCES.items():
        path = folder/name
        if not path.exists():
            req = Request(url,headers={'Range':section} if section else {})
            with urlopen(req, timeout=75) as response:
                if section and response.status!=206:
                    raise ValueError('Expected a versioned byte range')
                data=response.read(4_000_001)
                if len(data)>4_000_000: raise ValueError('Unexpected source size')
                path.write_bytes(data)
        h=digest(path.read_bytes())
        if not renew and old.get(name,{}).get('sha256')!=h:
            raise ValueError(f'{name} changed. Keep the existing release, review corrections and rights before publishing a new version.')
        inputs[name]=dict(url=url,byteRange=section,sha256=h)
    return inputs

def timestamps(ts):
    return datetime.fromtimestamp(ts,UTC)

def minute_rows(folder):
    with (folder/'prov.csv').open() as file:
        flagged=[(int(r['start_timestamp']),int(r['end_timestamp'])) for r in csv.DictReader(file)]
    for start,days in CHUNKS.items():
        origin=f'r{start}.csv'
        # Ranged requests can start and end in the middle of a row.
        lines=(folder/origin).read_text().splitlines()[1:-1]
        for day in days:
            rows=[]
            begin=int(datetime.fromisoformat(day+'T00:00:00+00:00').timestamp())
            if day=='2025-10-10': begin+=3600 # Exclude the 00:21 zero-volume interval.
            for cells in csv.reader(lines):
                ts=int(cells[0])
                if ts<begin or timestamps(ts).date().isoformat()!=day: continue
                op,hi,lo,close,volume=map(float,cells[1:])
                if ts!=begin+60*len(rows) or not 0<lo<=min(op,close)<=max(op,close)<=hi or not volume>0 or not all(map(math.isfinite,[op,hi,lo,close,volume])) or any(a<=ts<=b for a,b in flagged):
                    raise ValueError((day,cells))
                rows.append([ts,op,hi,lo,close,volume])
            if not rows or rows[-1][0]+60!=int(datetime.fromisoformat(day+'T00:00:00+00:00').timestamp())+86400: raise ValueError(day)
            yield dict(id='btc-'+day,kind='minute',input=origin,unit='USD per BTC',symbol='BTCUSD',label='BTC / USD · '+day,rows=rows)

def daily_rows(folder):
    with zipfile.ZipFile(folder/'ecb.zip') as z:
        reader=csv.DictReader(io.StringIO(z.read('eurofxref-hist.csv').decode()))
        data=list(reader)
        for currency in ['USD','GBP','JPY','CHF']:
            rows=[[x['Date'],float(x[currency])] for x in reversed(data) if '2007-01-01'<=x['Date']<='2025-12-31' and x[currency] not in ('N/A','')]
            yield dict(id='ecb-'+currency,kind='fx',input='ecb.zip',unit=currency+' per EUR',symbol='EUR'+currency,label='EUR / '+currency,rows=rows)
    with (folder/'ust.csv').open() as f:
        data=list(csv.DictReader(f))
        for tenor in [2,10,30]:
            key=f'{tenor} Yr'
            rows=[[datetime.strptime(x['Date'],'%m/%d/%Y').date().isoformat(),float(x[key])] for x in reversed(data) if x[key] not in ('N/A','')]
            yield dict(id='ust-'+str(tenor),kind='rate',input='ust.csv',unit='percent per year',symbol=f'UST{tenor}Y',label=f'US Treasury · {tenor}Y par',rows=rows)

def iso(t): return t.strftime('%Y-%m-%dT%H:%M:%SZ')
def observations(source):
    previous=''
    for row in source['rows']:
        if source['kind']=='minute':
            stamp=timestamps(row[0])
            at=stamp+timedelta(minutes=1)
            data=row[1:]
        else:
            stamp=datetime.fromisoformat(row[0]+'T00:00:00+00:00')
            at=stamp+timedelta(days=1) # Date label only. Never use as an intraday fixing.
            data=['','','',row[1],'']
        if iso(stamp)<=previous or not math.isfinite(data[3]): raise ValueError(source['id'])
        previous=iso(stamp)
        yield [source['id'],source['symbol'],iso(stamp),iso(at),*data]

def build(folder,version):
    inputs=acquire(folder,version is not None)
    prior=ROOT/'manifest.json'
    details=json.loads(prior.read_text()) if prior.exists() else {}
    if version and (version==details.get('version') or (ROOT/(version+'.parquet')).exists()):
        raise ValueError('New snapshot requires a distinct version')
    meta={'version':version or details['version'],'ingested':iso(datetime.now(UTC)) if version else details['ingested'],'inputs':inputs}
    data=[*minute_rows(folder),*daily_rows(folder)]
    con=duckdb.connect()
    con.execute("SET threads=1")
    with tempfile.TemporaryDirectory() as temp:
        stream=Path(temp)/'all.csv'
        with stream.open('w',newline='') as f:
            writer=csv.writer(f)
            writer.writerow(['dataset','symbol','observed','available_at','open_px','high_px','low_px','value','volume'])
            for source in data:
                writer.writerows(observations(source))
                source['sha256']=digest(json.dumps(source['rows'],separators=(',',':')).encode())
        con.execute("""CREATE TABLE samples AS SELECT * FROM read_csv(?,header=true,types={
        'dataset':'VARCHAR','symbol':'VARCHAR','observed':'TIMESTAMP','available_at':'TIMESTAMP',
        'open_px':'DOUBLE','high_px':'DOUBLE','low_px':'DOUBLE','value':'DOUBLE','volume':'DOUBLE'})""",[str(stream)])
        out=Path(temp)/'source.parquet'
        con.execute('COPY (SELECT * FROM samples ORDER BY dataset, observed) TO ? (FORMAT PARQUET, COMPRESSION ZSTD, ROW_GROUP_SIZE 2048)',[str(out)])
        blob=out.read_bytes()
    meta['parquet_sha256']=digest(blob)
    meta['series']=[{**{k:v for k,v in s.items() if k!='rows'},'count':len(s['rows'])} for s in data]
    if not version and meta!=details: raise ValueError('Refusing to replace a changed snapshot')
    (ROOT/(meta['version']+'.parquet')).write_bytes(blob)
    prior.write_text(json.dumps(meta,indent=2,ensure_ascii=True)+'\n',encoding='utf8')
    # Compact table strings avoid a huge inferred tuple and eager parsing of every observation.
    for s in data:
        s['rows']=json.dumps(s['rows'],separators=(',',':'))
    DEST.write_text('// Generated by tools/careers-data/snapshot.py. See NOTICE.md for data rights.\nexport const packet = '+json.dumps({**meta,'series':data},separators=(',',':'))+';\n',encoding='utf8')
    print(meta['version'],[(x['id'],x['count']) for x in meta['series']])

if __name__=='__main__':
    p=argparse.ArgumentParser()
    p.add_argument('folder',type=Path)
    p.add_argument('--new-version',type=str)
    args=p.parse_args()
    if args.new_version and not args.new_version.isalnum(): sys.exit('Use an alphanumeric version.')
    build(args.folder,args.new_version)
