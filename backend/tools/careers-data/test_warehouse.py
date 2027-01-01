import unittest
from datetime import datetime, timedelta
import sys
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parent))
from warehouse import snapshot, panel

class Availability(unittest.TestCase):
    def test_cutoff(self):
        start=datetime.fromisoformat("2025-04-07T00:00:00+00:00")
        rows=panel(['btc-2025-04-07'],['value','observed','available_at'],start,start+timedelta(minutes=5))
        self.assertEqual(len(rows),5)
        self.assertEqual(rows[0][1],start.replace(tzinfo=None))
        self.assertEqual(rows[-1][2],start.replace(tzinfo=None)+timedelta(minutes=5))
        self.assertTrue(all(r[0]>0 for r in rows))
        self.assertEqual([],panel(['btc-2025-04-07'],['value'],start,start))
        self.assertEqual([],panel(['ecb-USD'],['value'],start,start+timedelta(hours=23)))
        self.assertRaises(ValueError,panel,['btc-2025-04-07'],['*'],start,start)
    def test_snapshot(self):
        _,meta=snapshot()
        rows=panel([x['id'] for x in meta['series']],['symbol','value'],
                   datetime.fromisoformat("2007-01-01T00:00:00Z"),datetime.fromisoformat("2026-01-01T00:00:00Z"))
        self.assertEqual(len(rows),sum(x['count'] for x in meta['series']))
        self.assertEqual([v for s,v in rows if s=='UST10Y'][-1],4.18)
if __name__=='__main__':
    unittest.main()
