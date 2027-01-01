"""Synthetic smoke checks inside a disposable worker with no network."""
import http.client
import io
import json
import os
import random
import string
import subprocess
import tempfile
from pathlib import Path
import time
import wave
import zipfile
from reportlab.pdfgen.canvas import Canvas
from PIL import Image, ImageDraw, ImageFont

def step(op, ext, files, ok=200, **params):
    c = http.client.HTTPConnection('127.0.0.1', 8093, timeout=165)
    packet = {'step': {'op': op, 'args': params}, 'ext': ext,
              'files': [dict(ext=suffix, size=len(data)) for suffix, data in files]}
    body = json.dumps(packet).encode()+b'\n'+b''.join(raw for _, raw in files)
    c.request('POST','/step',body,headers={'Authorization':'Bearer '+os.environ['LIFEOS_TOOLBOX_KEY']})
    response = c.getresponse()
    print(op, response.status, flush=True)
    data = response.read()
    c.close()
    assert response.status == ok and data
    return ext, data

time.sleep(1)
def writer_sample(extra=''):
    buf=io.BytesIO()
    with zipfile.ZipFile(buf,'w') as z:
        z.writestr('mimetype','application/vnd.oasis.opendocument.text')
        z.writestr('META-INF/manifest.xml','<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0"><manifest:file-entry manifest:full-path="/" manifest:media-type="application/vnd.oasis.opendocument.text"/><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>')
        z.writestr('content.xml','<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" office:version="1.2"><office:body><office:text><text:h text:outline-level="1">Test</text:h><text:p>LifeOS</text:p>'+extra+'</office:text></office:body></office:document-content>')
    return ('odt',buf.getvalue())
_,pdf=step('document','pdf',[writer_sample()],paper='Original')
assert pdf.startswith(b'%PDF-')
step('document','pdf',[writer_sample('<office:script/>')],ok=422,paper='Original')
sample = ('txt', b'Test file')
lines = ('txt', b'one\none\ntwo')
assert step('lines','txt',[lines])[1]==b'one\ntwo'
step('compare','txt',[sample, lines])
step('csv','json',[('csv',b'name,count\nA,1')],columns='count',format='json')
step('json','json',[('json',b'{"a":1,"a":2}')],422)
step('xml','xml',[('xml',b'<sample>1</sample>')])
step('xml','xml',[('xml',b'<!DOCTYPE root><root/>')],422)
step('unzip','zip',[step('zip','zip',[sample,lines])])
bad = io.BytesIO()
with zipfile.ZipFile(bad,'w') as z:
    z.writestr('../file.txt', b'no')
step('unzip','zip',[('zip',bad.getvalue())],422)
assert step('scan','txt',[step('qr','png',[sample])])[1].strip()==sample[1]
doc = io.BytesIO()
canvas = Canvas(doc,pagesize=(600,800))
canvas.drawString(110,600,'Synthetic content')
canvas.showPage()
canvas.save()
pdf = ('pdf', doc.getvalue())
grid = io.BytesIO()
table = Canvas(grid,pagesize=(600,800))
for i, (a,b) in enumerate([('Heading','Quantity'),('Gates','7'),('=1+1','8')]):
    table.drawString(50,700-20*i,a)
    table.drawString(230,700-20*i,b)
table.showPage()
table.save()
source_grid = ('pdf', grid.getvalue())
with zipfile.ZipFile(io.BytesIO(step('pdf_word','docx',[source_grid])[1])) as z:
    cells = z.read('word/document.xml')
    assert cells.count(b'<w:tc>') == 6 and b'Quantity' in cells
csv_data = step('pdf_tables','csv',[source_grid])[1]
assert b"Gates,7" in csv_data and b"'=1+1,8" in csv_data
def ordered_batch():
    import pikepdf
    start=time.monotonic()
    photos=[]
    for i in range(200):
        page = Image.new('RGB', (320,480) if i%2==0 else (480,320), 'white')
        ImageDraw.Draw(page).text((20,20),f'Page {i+1:03}',fill='black')
        encoded=io.BytesIO()
        kind='PNG' if i % 3 else 'JPEG'
        page.save(encoded, format=kind)
        photos.append((kind.lower(),encoded.getvalue()))
    duplicate = json.loads(step('duplicates','json',photos[:-1]+photos[:1])[1])
    assert list(duplicate['matching_input_numbers'].values()) == [[1,200]]
    with zipfile.ZipFile(io.BytesIO(step('zip','zip',photos)[1])) as z:
        assert len(z.infolist())==200
        for i,(ext,expected) in enumerate(photos,1):
            assert z.read(f'file-{i:03}.{ext}')==expected
    merged = step('image_pdf','pdf',photos,paper='A4')
    with pikepdf.open(io.BytesIO(merged[1])) as doc:
        assert len(doc.pages)==200
        for i,page in enumerate(doc.pages):
            assert (page.MediaBox[2] < page.MediaBox[3]) == (i%2==0)
    print('200 images: duplicate detection, ordered archive and PDF in %.2fs' % (time.monotonic()-start), flush=True)
ordered_batch()
step('redact','pdf',[pdf],boxes='1,10,10,80,40')
step('redact','pdf',[pdf],422,boxes='2,10,10,80,40')
step('redactview','pdf',[pdf],boxes='1,10,10,80,40',frame='visible')
step('redactview','pdf',[pdf],422,boxes='1,10,10,80,40',frame='sheet')
step('split','zip',[step('merge','pdf',[pdf,pdf])])
step('stamp','pdf',[pdf],text='Private')
signed=step('signature','pdf',[pdf],text='Sample signer')
with zipfile.ZipFile(io.BytesIO(step('pdf_word','docx',[signed])[1])) as z:
    contents = z.read('word/document.xml')
    assert b'Sample signer' in contents and b'Synthetic content' in contents
step('signature','pdf',[pdf],ok=422,text='   ')
with zipfile.ZipFile(io.BytesIO(step('pdf_word','docx',[pdf])[1])) as z:
    assert b'Synthetic content' in z.read('word/document.xml')
limited=step('size_limit','pdf',[pdf],max='1',unit='KB',quality='High')
assert limited[1].startswith(b'%PDF-') and len(limited[1]) < len(pdf[1])
with zipfile.ZipFile(io.BytesIO(step('pdf_word','docx',[limited])[1])) as z:
    assert b'Synthetic content' in z.read('word/document.xml')
# A single short line can fit in 1 KB after object-stream compression. Use
# distinct printable text for the case where even lossless repacking cannot.
dense=io.BytesIO()
c=Canvas(dense,pagesize=(600,800))
c.setFont('Courier',10)
rng=random.Random(260)
rows=[''.join(rng.choices(string.ascii_letters,k=60)) for _ in range(40)]
for index,line in enumerate(rows):
    c.drawString(30,760-17*index,line)
c.showPage()
c.save()
oversize=step('size_limit','pdf',[('pdf',dense.getvalue())],max='1',unit='KB',quality='High')
assert 1000 <= len(oversize[1]) <= len(dense.getvalue())
with zipfile.ZipFile(io.BytesIO(step('pdf_word','docx',[oversize])[1])) as z:
    text=z.read('word/document.xml')
    assert all(line.encode() in text for line in rows)
print('PDF bytes: small, repacked, dense target miss',len(pdf[1]),len(limited[1]),len(oversize[1]))
# Exact decimal sizes. The large uncompressed content stream contains
# legitimate PDF comments, plus one independently verifiable text object.
def size_fixture():
    large = io.BytesIO()
    c = Canvas(large, pagesize=(600,800), pageCompression=0)
    c.drawString(110, 600, 'Preserved searchable line')
    c.showPage()
    c.save()
    import pikepdf
    with pikepdf.open(io.BytesIO(large.getvalue())) as candidate:
        page = candidate.pages[0]
        content = page.Contents.read_bytes()
        block = b'%' + b' document sample' * 60 + b'\n'
        def build(n):
            page.Contents = candidate.make_stream(content + block * (n // len(block)) + b' ' * (n % len(block)))
            buf = io.BytesIO()
            candidate.save(buf, compress_streams=False)
            return buf.getvalue()
        n = 37998000
        for _ in range(3):
            data = build(n)
            if len(data) == 38000000:
                break
            n += 38000000 - len(data)
        assert len(data) == 38000000
    result = step('size_limit','pdf',[('pdf',data)],max='5',unit='MB',quality='High')
    assert 0 < len(result[1]) < 5000000
    with pikepdf.open(io.BytesIO(result[1]), attempt_recovery=False) as reopened:
        assert len(reopened.pages) == 1
        assert b'Preserved searchable line' in reopened.pages[0].Contents.read_bytes()
size_fixture()
step('image','jpg',[step('preview','png',[pdf])],quality='90',format='jpg')
pic=Image.new('RGB',(1200,1400),'white')
pen=ImageDraw.Draw(pic)
font=ImageFont.truetype('/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf',39)
for n in range(20):
    pen.text((20,60*n+35),'Practice today with another sample document.',font=font,fill='black')
data=io.BytesIO()
pic.save(data,format='PNG')
img=step('orient','png',[('png',data.getvalue())])
assert len(step('target','jpg',[img],kb='150')[1]) <= 150*1024
step('cutout','png',[img],tolerance='20')
step('palette','json',[img],colors='6')
step('doc_diff','txt',[writer_sample(),sample])
step('tables','csv',[writer_sample('<table><table-row><table-cell>Test</table-cell></table-row></table>')])
step('aax','mp3',[('aax',b'invalid')],422,bitrate='64')
book = step('image_pdf','pdf',[img,img],paper='A4')
pages = step('pdf_images','zip',[book],format='jpg')
with zipfile.ZipFile(io.BytesIO(pages[1])) as z:
    assert z.namelist() == ['page-0001.jpg', 'page-0002.jpg']
    assert Image.open(io.BytesIO(z.read(z.namelist()[0]))).format == 'JPEG'
scan=step('ocr','pdf',[step('clean','png',[img],angle='0')],lang='eng+ara')
scans=step('merge','pdf',[scan,scan])
prepared=step('size_limit','pdf',[scans],max='10',unit='MB',quality='Balanced')
assert len(prepared[1])<10000000
with zipfile.ZipFile(io.BytesIO(step('split','zip',[prepared])[1])) as z:
    assert len(z.namelist())==2
audio = io.BytesIO()
with wave.open(audio,'wb') as f:
    f.setnchannels(1)
    f.setsampwidth(2)
    f.setframerate(16000)
    f.writeframes(bytes(32000))
sound=step('audio','mp3',[('wav',audio.getvalue())],format='mp3',rate='44100')
step('inspect','json',[sound])
peaks=json.loads(step('timeline','json',[sound])[1])
assert len(peaks['peaks'])==256 and not any(peaks['peaks']) and not peaks['strip']
# Exercise only unprotected AAC audio generated from synthetic silence.
with tempfile.TemporaryDirectory(dir='/tmp') as scratch:
    source = Path(scratch, 'test.wav')
    source.write_bytes(audio.getvalue())
    title = Path(scratch, 'sample.m4a')
    subprocess.run(['ffmpeg','-nostdin','-loglevel','error','-threads','1',
                    '-i',source,'-c:a','aac','-metadata','title=Workshop',
                    '-metadata','artist=Sample Author',title],check=True,timeout=15)
    converted=step('aax','mp3',[('aax', title.read_bytes())],bitrate='64')
    assert converted[1].startswith(b'ID3') and b'Workshop' in converted[1]
    video = Path(scratch,'sample.mp4')
    subprocess.run(['ffmpeg','-nostdin','-loglevel','error',
                    '-f','lavfi','-i','color=c=teal:s=128x128:d=1',
                    '-c:v','mpeg4','-threads','1',video],check=True,timeout=15)
    movie=('mp4',video.read_bytes())
    strip=json.loads(step('timeline','json',[movie])[1])
    assert strip['strip'].startswith('/9j/') and not strip['peaks']
    captions=('srt', b'1\n00:00:00,010 --> 00:00:00,500\nTest caption\n\n')
    combined=step('mux','mkv',[movie,captions])
    inspected=json.loads(step('inspect','json',[combined])[1])
    assert any(t['codec_type']=='subtitle' for t in inspected['streams'])
step('join','mp3',[sound,sound])
print('Synthetic worker checks passed')
