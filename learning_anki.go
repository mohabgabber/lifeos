package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// Process an untrusted collection in an isolated Python interpreter with no
// inherited environment, a read-only in-memory database and bounded resources.
// Never extract named files, execute templates or render HTML from the deck.
const readAnki = `import base64, ctypes, html, io, json, os, re, resource, sqlite3, sys, zipfile
resource.setrlimit(resource.RLIMIT_AS,(384<<20,384<<20))
resource.setrlimit(resource.RLIMIT_CPU,(7,7))
resource.setrlimit(resource.RLIMIT_FSIZE,(0,0))
z=zipfile.ZipFile(io.BytesIO(sys.stdin.buffer.read((64<<20)+1)))
names=z.namelist()
if len(names)>20000 or len(names)!=len(set(names)): raise ValueError()
modern="collection.anki21b" in names
if modern:
 lib=ctypes.CDLL("libzstd.so.1")
 lib.ZSTD_decompress.argtypes=[ctypes.c_void_p,ctypes.c_size_t,ctypes.c_char_p,ctypes.c_size_t]
 lib.ZSTD_decompress.restype=ctypes.c_size_t
def read(name,limit):
 info=z.getinfo(name)
 if info.file_size>limit or info.flag_bits&1: raise ValueError()
 data=z.read(name)
 if modern:
  dst=ctypes.create_string_buffer(limit)
  n=lib.ZSTD_decompress(dst,limit,data,len(data))
  if n>limit: raise ValueError()
  data=dst[:n]
 return data
raw=read("collection.anki21b" if modern else "collection.anki21" if "collection.anki21" in names else "collection.anki2",64<<20)
if not raw.startswith(b"SQLite format 3\0"):raise ValueError()
db=sqlite3.connect(":memory:")
db.deserialize(raw)
del raw
db.execute("pragma trusted_schema=off")
db.execute("pragma query_only=on")
db.execute("pragma temp_store=memory")
db.setlimit(sqlite3.SQLITE_LIMIT_LENGTH,4<<20)
db.setlimit(sqlite3.SQLITE_LIMIT_ATTACHED,0)
def allow(op,table,col,database,source):
 if source: return sqlite3.SQLITE_DENY
 if op==sqlite3.SQLITE_SELECT or op==sqlite3.SQLITE_READ and database=='main' and table in ['cards','notes','col','decks','revlog']: return sqlite3.SQLITE_OK
 return sqlite3.SQLITE_DENY
db.set_authorizer(allow)
if modern:
 decks={str(k):v.replace('\x1f','::') for k,v in db.execute('select id,name from decks limit 2000')}
else:
 decks={k:v['name'] for k,v in json.loads(db.execute('select decks from col limit 1').fetchone()[0]).items()}
def number(src,i):
 v=0
 for n in range(10):
  x=src[i];i+=1;v|=(x&127)<<(n*7)
  if x<128:return v,i
 raise ValueError()
def messages(src):
 i=0
 while i<len(src):
  key,i=number(src,i);tag=key>>3
  if key&7==0:_,i=number(src,i)
  elif key&7==2:
   n,i=number(src,i)
   if i+n>len(src):raise ValueError()
   yield tag,src[i:i+n]
   i+=n
  else:raise ValueError()
files={}
if 'media' in names:
 info=read('media',2<<20)
 if modern:
  for n,(k,m) in enumerate(messages(info)):
   if k==1:
    for tag,b in messages(m):
     if tag==1:files[b.decode()]=str(n)
 else:files={v:k for k,v in json.loads(info).items() if k.isdigit()}
media={}
total=0
def asset(filename):
 global total
 key=files.get(html.unescape(filename))
 if not key:return ''
 ext=os.path.splitext(filename)[1].lower()
 if ext not in ['.png','.jpg','.jpeg','.mp3','.m4a','.wav','.aac','.ogg','.flac']:return ''
 slot='assets/a'+key+ext
 if slot not in media:
  b=read(key,8<<20)
  total+=len(b)
  if total>32<<20:raise ValueError()
  media[slot]=base64.b64encode(b).decode()
 return slot
img=re.compile(r"""<img\b[^>]*?\bsrc\s*=\s*["']([^"']+)""",re.I)
audio=re.compile(r"\[sound:([^\]]+)\]",re.I)
cloze=re.compile(r"\{\{c(\d+)::([^{}]+?)\}\}",re.I)
def text(s):
 t=re.sub(r'<(?:br\s*/?|/div|/p)>','\n',s,flags=re.I)
 t=html.unescape(re.sub(r'<[^>]+>','',audio.sub('',t))).strip()
 return t
cards=[]
unsupported=0
for cid,did,idx,f,tags in db.execute("select c.id,c.did,c.ord,n.flds,n.tags from cards c join notes n on n.id=c.nid order by c.id limit 12001"):
 front,*back=[text(v) for v in f.split('\x1f')]
 picture=img.search(f);sound=audio.search(f)
 image=asset(picture[1]) if picture else ''
 snd=asset(sound[1]) if sound else ''
 if picture and not image or sound and not snd:unsupported+=1
 if cloze.search(front):
  def gap(m):
   body=m[2].split('::')[0]
   return '{{'+body+'}}' if int(m[1])==idx+1 else body
  front=cloze.sub(gap,front)
 elif idx==1 and back:front,back=back[0],[front]+back[1:]
 elif idx>1:unsupported+=1
 if not front and (image or snd):front='Identify this item'
 cards.append(dict(id='a'+str(cid),front=front,back='\n'.join(back).strip() or ('Review the attachment' if image or snd else ''),deck=decks.get(str(did),'Imported'),tags=tags.split(),audio=snd,image=image))
events=[]
try:
 for t,c,e in db.execute("select id,cid,ease from revlog order by id limit 10001"):
  if e in (1,2,3,4):events.append([t,c,e])
except sqlite3.OperationalError:pass
print(json.dumps(dict(cards=cards,events=events,media=media,unsupported=unsupported),ensure_ascii=False))`

func unpackAnki(ctx context.Context, raw []byte, name, checksum string) (learnBundle, error) {
	b := learnBundle{Mimes: map[string]string{}, Files: map[string][]byte{}}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-I", "-S", "-c", readAnki)
	cmd.Env = []string{"LC_ALL=C.UTF-8"}
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return b, err
	}
	if err = cmd.Start(); err != nil {
		return b, bad("Anki reader unavailable on this server")
	}
	output, readErr := io.ReadAll(io.LimitReader(out, 52<<20))
	out.Close()
	err = cmd.Wait()
	var result struct {
		Cards       []learnCard
		Media       map[string][]byte
		Events      [][3]int64
		Unsupported int
	}
	if err != nil || readErr != nil || json.Unmarshal(output, &result) != nil || len(result.Cards) == 0 {
		return b, bad("Could not read this Anki export. Try a smaller .apkg file or export with legacy support.")
	}
	if len(result.Cards) > 12000 || len(result.Events) > 10000 {
		return b, bad("Split the deck into exports of up to 12,000 cards and 10,000 reviews")
	}
	for key, raw := range result.Media {
		if !coursePath.MatchString(key) {
			return b, bad("Invalid attachment in Anki deck")
		}
		mime := learnMime(key, raw, int64(len(raw)))
		if !strings.HasPrefix(mime, "image/") && !strings.HasPrefix(mime, "audio/") {
			result.Unsupported++
			continue
		}
		b.Mimes[key] = mime
		b.Files[key] = raw
	}
	ids := map[string]bool{}
	for i := range result.Cards {
		c := &result.Cards[i]
		ids[c.ID] = true
		if b.Mimes[c.Image] == "" {
			c.Image = ""
		}
		if b.Mimes[c.Audio] == "" {
			c.Audio = ""
		}
	}
	for _, event := range result.Events {
		at := time.UnixMilli(event[0]).UTC()
		card := fmt.Sprintf("a%d", event[1])
		if !ids[card] || event[2] < 1 || event[2] > 4 || at.Year() < 1990 || at.After(time.Now().Add(24*time.Hour)) {
			continue
		}
		b.Reviews = append(b.Reviews, reviewEvent{ID: fmt.Sprintf("anki%d", event[0]), Card: card, Grade: []string{"", "Again", "Hard", "Good", "Easy"}[event[2]], At: event[0], Day: at.Format(time.DateOnly), Algorithm: learnAlgorithm, Revision: 1})
	}
	desc := fmt.Sprintf("Anki · %d reviews available. Custom templates are converted to plain text.", len(b.Reviews))
	if result.Unsupported > 0 {
		desc += fmt.Sprintf(" %d unsupported media or template references.", result.Unsupported)
	}
	b.Course = learnCourse{Package: "anki-" + checksum, Revision: 1, Title: strings.TrimSuffix(name, name[len(name)-5:]), Summary: desc, Cards: result.Cards, Lessons: []learnLesson{}, Questions: []learnQuestion{}}
	return b, b.Course.validate(b.Mimes)
}
