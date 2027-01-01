-- Only synthetic rows for the disposable release-check database.
BEGIN;
INSERT INTO household(name,currency) VALUES ('Restore drill','EGP');
INSERT INTO members(id,email,name,hash,role) VALUES
 ('sample-owner','owner@example.test','First','fixture','owner'),
 ('sample-member','member@example.test','Second','fixture','member');
INSERT INTO sessions(digest,member,expires) VALUES ('fixture','sample-owner',now()+interval '1 hour');
INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('sample-owner','finance','fixture');
INSERT INTO lifeos_app_policy(member,app,enabled,quota_mb) VALUES ('sample-member','music',false,16);
INSERT INTO lifeos_notice(member,app,event,subject) VALUES ('sample-owner','daily','due','routine');
INSERT INTO entries(id,owner,body) VALUES
 ('account','sample-owner','{"kind":"account","name":"Test account","subtype":"bank","amount":"100","currency":"EGP","visibility":"private","version":1,"date":"2025-10-01"}');
INSERT INTO finance_journal(id,owner,body,key_hash,fingerprint) VALUES
 ('receipt','sample-owner','{"accountId":"account","kind":"expense","amount":"10","currency":"EGP","date":"2025-10-15"}','key','hash');
INSERT INTO finance_posting(journal_id,ordinal,bucket,account_id,currency,amount) VALUES
 ('receipt',1,'account','account','EGP',-10),('receipt',2,'expense',NULL,'EGP',10);
INSERT INTO finance_prices(listing,source,basis,observed_at,day,quality,close) VALUES
 ('TEST','manual','raw','2025-10-15T10:30:00Z','2025-10-15','manual',125.25);
INSERT INTO lifeos_item(app,owner,id,kind,payload) VALUES
 ('mind-journal','sample-owner','entry','note',decode('ee00ff','hex')),
 ('research','sample-member','source','batch',decode('aabb','hex')),
 ('music','sample-member','track','track',decode('010203','hex'));
INSERT INTO research_index(owner,batch,item,terms,payload) VALUES
 ('sample-member','source','paper','term:1',decode('ccdd','hex'));
INSERT INTO lifeos_file(app,owner,item,slot,id,total,fingerprint) VALUES
 ('music','sample-member','track','original','part-file',5,'part');
INSERT INTO lifeos_file_part(app,file_id,part,sealed) VALUES
 ('music','part-file',0,decode('0011ffaacc','hex'));
COMMIT;
