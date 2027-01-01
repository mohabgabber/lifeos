"""Read only the verified release and enforce an availability cutoff before returning a panel."""
from __future__ import annotations
import argparse, csv, hashlib, json, sys
from pathlib import Path
from datetime import datetime, timezone
import duckdb

ROOT = Path(__file__).resolve().parent
COLUMNS = ('dataset','symbol','observed','available_at','open_px','high_px','low_px','value','volume')
def snapshot():
    meta=json.loads((ROOT/'manifest.json').read_text())
    file=ROOT/(meta['version']+'.parquet')
    if hashlib.sha256(file.read_bytes()).hexdigest()!=meta['parquet_sha256']:
        raise ValueError('The snapshot checksum has changed')
    return file,meta

def panel(ids:list[str], columns:list[str], start:datetime, asof:datetime, limit:int=50000):
    file,meta=snapshot()
    if not ids or set(ids)-{x['id'] for x in meta['series']}:
        raise ValueError("Unknown source")
    if not columns or set(columns)-set(COLUMNS) or len(set(columns))!=len(columns):
        raise ValueError("Unknown or repeated column")
    if not 1<=limit<=50000 or not asof.tzinfo or not start.tzinfo or start>asof:
        raise ValueError('Choose 1–50000 rows and ordered timestamps with a timezone')
    utc=lambda d:d.astimezone(timezone.utc).replace(tzinfo=None)
    with duckdb.connect() as con:
        return con.execute('SELECT '+','.join(columns)+''' FROM read_parquet(?)
        WHERE dataset IN (SELECT unnest(?)) AND observed>=? AND available_at<=?
        ORDER BY available_at, dataset LIMIT ?''',[str(file),ids,utc(start),utc(asof),limit]).fetchall()

if __name__=='__main__':
    p=argparse.ArgumentParser()
    p.add_argument('ids',nargs='+')
    p.add_argument('--columns',nargs='+',default=list(COLUMNS))
    p.add_argument('--start',type=datetime.fromisoformat,required=True)
    p.add_argument('--asof',type=datetime.fromisoformat,required=True)
    p.add_argument('--limit',type=int,default=50000)
    a=p.parse_args()
    result=panel(a.ids,a.columns,a.start,a.asof,a.limit)
    out=csv.writer(sys.stdout)
    out.writerow(a.columns)
    out.writerows(result)
