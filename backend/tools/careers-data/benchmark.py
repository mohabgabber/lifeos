"""Optional local-only benchmark. Default is DuckDB. QuestDB is never started by this script."""
from __future__ import annotations
import argparse, concurrent.futures, contextlib, hashlib, json, os, statistics, tempfile, threading, time, uuid
from pathlib import Path
import duckdb
import psutil
from warehouse import snapshot

# Market inputs contain bars and fixings. Never relabel them ticks or quotes.
SAMPLES=[
 ('currency','ecb-USD'),
 ('bars','btc-2025-10-01'),
 ('curve','ust-10'),
]
SQL={
 'five_year_chart': "SELECT ts, px FROM {currency} WHERE ts>='2021-01-01T00:00:00' ORDER BY ts",
 'minute_session': "SELECT ts, px FROM {bars} ORDER BY ts",
 'notebook_resume': "SELECT count(*), min(px), max(px) FROM {curve} WHERE ts<'2025-07-01T00:00:00'",
 'asof': "SELECT b.ts,b.px,f.px FROM {bars} b ASOF JOIN {currency} f",
}
def fingerprint(rows):
    def clean(x):
        if hasattr(x,'isoformat'):
            return x.replace(tzinfo=None).isoformat()
        return x
    return hashlib.sha256(json.dumps([[clean(v) for v in r] for r in rows],allow_nan=False).encode()).hexdigest()

def size(folder):
    if folder is None: return None
    return sum(f.stat().st_size for f in folder.rglob('*') if f.is_file())

def benchmark(folder:Path|None, concurrency:int, quest:bool, server_pid:int|None):
    file,metadata=snapshot()
    tag='career_bench_'+uuid.uuid4().hex[:14]+'_'
    names={k:tag+k for k,_ in SAMPLES}
    with duckdb.connect() as read:
        inputs={k:read.execute('SELECT available_at,value FROM read_parquet(?) WHERE dataset=? ORDER BY available_at',[str(file),symbol]).fetchall() for k,symbol in SAMPLES}
    if quest:
        import psycopg
        def connect():
            return psycopg.connect(host='127.0.0.1',port=8812,user=os.environ['QDB_USER'],password=os.environ['QDB_PASSWORD'],dbname='qdb',autocommit=True,connect_timeout=4,prepare_threshold=None)
    else:
        def connect(): return duckdb.connect(str(folder/'results.duckdb'))
    process=psutil.Process(server_pid if quest else os.getpid()) if not quest or server_pid else None
    before=size(folder)
    report=dict(engine='questdb' if quest else 'duckdb',version=metadata['version'],workers=concurrency,queries={},peak_rss_bytes=None)
    stop=threading.Event()
    def watch():
        while not stop.is_set():
            if process: report['peak_rss_bytes']=max(report['peak_rss_bytes'] or 0,process.memory_info().rss)
            stop.wait(.02)
    monitor=threading.Thread(target=watch,daemon=True)
    monitor.start()
    created=[]
    try:
        with contextlib.closing(connect()) as writer:
            try:
                start=time.perf_counter()
                count=0
                for k,values in inputs.items():
                    writer.execute(f'CREATE TABLE {names[k]} (ts TIMESTAMP, px DOUBLE)'+(' TIMESTAMP(ts) PARTITION BY DAY BYPASS WAL' if quest else ''))
                    created.append(names[k])
                    for offset in range(0,len(values),250):
                        # Trusted timestamps and numeric prices from the hash-verified pack only.
                        payload=','.join("('"+ts.isoformat()+"',"+repr(float(px))+")" for ts,px in values[offset:offset+250])
                        writer.execute('INSERT INTO '+names[k]+' VALUES '+payload)
                    count+=len(values)
                report['rows_per_second']=count/(time.perf_counter()-start)
                if not quest: writer.execute('CHECKPOINT')
                after=size(folder)
                report['disk_delta_bytes']=after-before if after is not None else None
                for k,template in SQL.items():
                    sql=template.format(**names)
                    if k=='asof': sql+=('' if quest else ' ON b.ts>=f.ts')+' ORDER BY b.ts'
                    def once(_):
                        with contextlib.closing(connect()) as r:
                            tic=time.perf_counter()
                            data=r.execute(sql).fetchall()
                            elapsed=1000*(time.perf_counter()-tic)
                            return elapsed,fingerprint(data),len(data)
                    cold,digest,n=once(0)
                    with concurrent.futures.ThreadPoolExecutor(concurrency) as pool:
                        batch=list(pool.map(once,range(3*concurrency)))
                    if any(h!=digest or l!=n for _,h,l in batch): raise RuntimeError('Inconsistent results')
                    report['queries'][k]=dict(first_ms=cold,warm_median_ms=statistics.median(r[0] for r in batch),rows=n,sha256=digest)
            finally:
                # Only fresh, randomly named scratch tables created by this invocation.
                for table in reversed(created): writer.execute('DROP TABLE '+table)
    finally:
        stop.set()
        monitor.join()
    return report

if __name__=='__main__':
    p=argparse.ArgumentParser()
    p.add_argument('--questdb',action='store_true')
    p.add_argument('--questdb-root',type=Path)
    p.add_argument('--questdb-pid',type=int)
    p.add_argument('--workers',default=3,type=int,choices=range(1,17))
    a=p.parse_args()
    with tempfile.TemporaryDirectory() as folder:
        local=benchmark(Path(folder),a.workers,False,None)
        print(json.dumps(local,indent=2))
    if a.questdb:
        other=benchmark(a.questdb_root,a.workers,True,a.questdb_pid)
        print(json.dumps(other,indent=2))
        for k,v in local['queries'].items():
            if v['sha256']!=other['queries'][k]['sha256']: raise SystemExit('Results disagree on '+k)
