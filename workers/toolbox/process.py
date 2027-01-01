"""Isolated parser. Only fixed program names and generated leaf paths reach exec."""
import errno
import json
import os
from pathlib import Path
import re
import resource
import seccomp
import shutil
import subprocess
import warnings
import zipfile


def sandbox(office=False,audiobook=False):
    for kind, n in [(resource.RLIMIT_CPU, 175 if audiobook else 125), (resource.RLIMIT_AS, (2048 if office else 820) << 20),
                    (resource.RLIMIT_FSIZE, (160 if audiobook else 96) << 20), (resource.RLIMIT_NOFILE, 96),
                    (resource.RLIMIT_CORE, 0)]:
        resource.setrlimit(kind, (n, n))
    policy = seccomp.SyscallFilter(defaction=seccomp.ALLOW)
    # Writer uses Unix IPC internally. No IP sockets or external
    # connections are permitted, even when the renderer spawns helpers.
    for call in ('socket','socketpair'):
        condition=[seccomp.Arg(0,seccomp.NE,1)] if office else []
        policy.add_rule(seccomp.ERRNO(errno.EPERM),call,*condition)
    for call in ('connect', 'sendto', 'ptrace', 'mount', 'unshare',
                 'process_vm_readv', 'process_vm_writev', 'kill', 'io_uring_setup', 'setsid',
                 'setpgid', 'bpf', 'pidfd_getfd', 'pidfd_send_signal'):
        policy.add_rule(seccomp.ERRNO(errno.EPERM), call)
    policy.load()


def require(ok):
    if not ok:
        raise ValueError()


def run(*args, out=None, accept=(0,),timeout=110):
    with open(out or os.devnull, 'wb') as stream:
        r = subprocess.run([str(s) for s in args], stdout=stream, stdin=subprocess.DEVNULL,
                           stderr=subprocess.DEVNULL, timeout=timeout, check=False)
    require(r.returncode in accept)


def read_packet():
    with open('packet', 'rb') as f:
        spec = json.loads(f.readline(65536))
        require(1 <= len(spec['files']) <= 300)
        paths = []
        extended=spec['step']['op']=='aax' and len(spec['files'])==1
        for n, entry in enumerate(spec['files']):
            ext, size = entry['ext'], entry['size']
            require(re.fullmatch('[a-z0-9]{1,10}', ext) and 1 <= size <= (160 if extended and ext=='aax' else 96) << 20)
            p = Path(f'in{n}.{ext}')
            paths.append(p)
            with p.open('wb') as target:
                while size:
                    data = f.read(min(1 << 20, size))
                    require(data)
                    target.write(data)
                    size -= len(data)
        require(not f.read(1))
        Path('packet').unlink()
        return spec['step']['op'], spec['step']['args'], paths, spec['ext']


def rect(data):
    x, y, w, h = map(float, data.split(','))
    require(0 <= x < x+w <= 100 and 0 <= y < y+h <= 100)
    return x, y, w, h


def pixels(box, width, height):
    import math
    x, y, w, h = box
    return (int(x*width/100), int(y*height/100),
            math.ceil((x+w)*width/100), math.ceil((y+h)*height/100))


def load_image(p):
    from PIL import Image, ImageOps
    Image.MAX_IMAGE_PIXELS = 24000000
    warnings.simplefilter('error', Image.DecompressionBombWarning)
    with Image.open(p, formats=['PNG', 'JPEG', 'TIFF', 'BMP', 'WEBP']) as im:
        require(getattr(im, 'n_frames', 1) == 1)
        im = ImageOps.exif_transpose(im).convert('RGBA')
        clean = Image.new('RGB', im.size, 'white')
        clean.paste(im, mask=im.getchannel('A'))
        return clean


def image_ops(op, args, files, output):
    from PIL import Image, ImageOps, ImageFilter
    if op == 'metadata':
        with Image.open(files[0], formats=['PNG','JPEG','TIFF','BMP','WEBP']) as img:
            exif = img.getexif()
            output.write_text(json.dumps(dict(size=img.size, format=img.format, gps=34853 in exif,
                                         tags={str(k): str(v)[:2048] for k, v in exif.items()}), indent=2))
            return
    if op == 'sheet':
        cols = int(args['columns'])
        im = Image.new('RGB', (cols*216, 168*((len(files)+cols-1)//cols)), '#22242c')
        for n, f in enumerate(files):
            pic = load_image(f)
            pic.thumbnail((208, 160))
            im.paste(pic, (216*(n % cols)+4, 168*(n//cols)+4))
    else:
        im = load_image(files[0])
        if op == 'target':
            import io
            target = int(args['kb']) * 1024
            require(5120 <= target <= 96 << 20)
            # Prefer resolution. Find the best JPEG quality fitting the limit.
            for attempt in range(20):
                low, high, best = 35, 96, None
                while low <= high:
                    quality = (low + high) // 2
                    buf = io.BytesIO()
                    im.save(buf, format='JPEG', quality=quality)
                    if buf.tell() <= target:
                        low, best = quality + 1, buf.getvalue()
                    else:
                        high = quality - 1
                if best:
                    output.write_bytes(best)
                    return
                im.thumbnail((max(1,im.width*3//4), max(1,im.height*3//4)))
            raise ValueError()
        elif op == 'palette':
            count = int(args['colors'])
            require(2 <= count <= 20)
            im.thumbnail((512,512))
            reduced = im.quantize(colors=count)
            colors = reduced.getpalette()
            shades = [{'hex':'#%02x%02x%02x' % tuple(colors[i*3:i*3+3]),
                       'share':round(n/(im.width*im.height),4)}
                      for n,i in sorted(reduced.getcolors(),reverse=True)]
            output.write_text(json.dumps(shades,indent=2))
            return
        elif op == 'cutout':
            from PIL import ImageChops
            gap = int(args['tolerance'])
            require(0 <= gap <= 150)
            bg = Image.new('RGB',im.size,im.getpixel((0,0)))
            alpha = ImageChops.difference(im,bg).convert('L').point(lambda d: 255 if d>gap else 0)
            im.putalpha(alpha)
        elif op == 'orient':
            im.save('image.png')
            run('tesseract','image.png','stdout','-l','osd','--psm',0,out='direction',accept=(0,1))
            angle = re.search(r'Rotate:\s*(\d+)', Path('direction').read_text())
            if angle:
                im = im.rotate(-int(angle[1]), expand=True)
        elif op == 'clean':
            im = ImageOps.autocontrast(im.convert('L'), cutoff=1).filter(ImageFilter.MedianFilter(3))
            if int(args['angle']):
                im = im.rotate(-int(args['angle'])/10, resample=Image.Resampling.BICUBIC, expand=True, fillcolor=255)
        elif op == 'rotate':
            im = im.rotate(-int(args['angle']), expand=True)
        elif op == 'crop':
            im = im.crop(pixels(rect(args['box']), *im.size))
        elif op in ('resize','thumb'):
            im.thumbnail((int(args['edge']),)*2, Image.Resampling.LANCZOS)
        elif op == 'scan':
            im.save('image.png')
            run('zbarimg','-q','--raw','-Sdisable','-Sqrcode.enable','image.png',out=output)
            return
        else:
            require(op in ('strip','image'))
    im.save(output, quality=int(args.get('quality',88)))


def pdf_ops(op, args, files, output):
    import pikepdf as pdf
    from reportlab.pdfgen.canvas import Canvas
    from PIL import ImageDraw
    if op == 'image_pdf':
        from reportlab.lib.pagesizes import A4, letter, landscape
        paper = {'A4': A4, 'Letter': letter}[args['paper']]
        target = Canvas(str(output), pagesize=paper, pageCompression=1)
        for path in files:
            with load_image(path) as image:
                w, h = landscape(paper) if image.width > image.height else paper
                target.setPageSize((w, h))
                scale = min((w - 32) / image.width, (h - 32) / image.height)
                width, height = image.width * scale, image.height * scale
                target.drawInlineImage(image, (w-width)/2, (h-height)/2, width, height)
                target.showPage()
        target.save()
        return
    source = files[0]
    if source.suffix == '.pdf':
        doc = pdf.open(source)
        count = len(doc.pages)
        require(1 <= count <= 500)
    else:
        require(op in ('ocr','text'))
        count = 1

    def raster(n):
        if source.suffix == '.pdf':
            area = ['-cropbox'] if op == 'redactview' else []
            run('pdftoppm',*area,'-f',n,'-l',n,'-scale-to','2400','-singlefile','-png',source,'page')
            return load_image('page.png')
        return load_image(source)

    if op == 'pdf_images':
        fmt = args['format']
        require(fmt in ('jpg', 'png'))
        with zipfile.ZipFile(output, 'w', compression=zipfile.ZIP_STORED) as bundle:
            for n in range(1, count+1):
                path = Path(f'page-{n:04d}.{fmt}')
                with raster(n) as image:
                    image.save(path, quality=92)
                bundle.write(path)
                path.unlink()
        return
    if op == 'text' and source.suffix == '.pdf':
        run('pdftotext','-layout', source, output)
        return
    if op == 'preview':
        raster(1).save(output)
        return
    if op in ('redact','redactview'):
        require(args.get('frame', 'sheet') == ('visible' if op == 'redactview' else 'sheet'))
        # No object from the original document enters the new PDF. Render
        # annotations, cover pixels, then rebuild with one lossless RGB image
        # per page. Verify the actual images embedded in the saved file.
        boxes = {}
        for line in args['boxes'].strip().splitlines():
            page, region = line.split(',', 1)
            require(1 <= int(page) <= count)
            boxes.setdefault(int(page), []).append(rect(region))
        require(boxes and count <= 80)
        result = pdf.Pdf.new()
        import zlib
        for n in range(1,count+1):
            im = raster(n)
            for box in boxes.get(n, []):
                ImageDraw.Draw(im).rectangle(pixels(box,*im.size), fill='black')
            w, h = im.size
            pg = result.add_blank_page(page_size=(w/2,h/2))
            obj = result.make_stream(zlib.compress(im.tobytes(), 5))
            obj.Type, obj.Subtype = pdf.Name.XObject, pdf.Name.Image
            obj.Width, obj.Height, obj.BitsPerComponent = w, h, 8
            obj.ColorSpace, obj.Filter = pdf.Name.DeviceRGB, pdf.Name.FlateDecode
            pg.Resources = pdf.Dictionary(XObject=pdf.Dictionary(Im=obj))
            pg.Contents = result.make_stream(f'q {w/2} 0 0 {h/2} 0 0 cm /Im Do Q'.encode())
        result.save(output)
        with pdf.open(output) as check:
            require(len(check.pages) == count and '/Metadata' not in check.Root and '/Info' not in check.trailer)
            for n, pg in enumerate(check.pages, 1):
                require('/Annots' not in pg and len(pg.images)==1)
                im = pdf.PdfImage(pg.images['/Im']).as_pil_image()
                for box in boxes.get(n, []):
                    require(im.crop(pixels(box,*im.size)).getbbox() is None)
        run('pdftotext',output,'plain')
        require(not Path('plain').read_bytes().strip())
        return

    result = pdf.Pdf.new()
    if op in ('ocr','text'):
        require(count <= 80 and args['lang'] in ('eng','ara','eng+ara'))
        for n in range(1,count+1):
            raster(n).save('page.png', dpi=(220,220))
            run('tesseract','page.png','read','-l',args['lang'], 'pdf' if op=='ocr' else 'txt')
            if op == 'text':
                Path('read.txt').rename(output)
                return
            with pdf.open('read.pdf') as page:
                result.pages.extend(page.pages)
    elif op == 'merge':
        for p in files:
            with pdf.open(p) as part:
                require(0 < len(part.pages) <= 500-len(result.pages))
                result.pages.extend(part.pages)
    elif op == 'pages':
        for chunk in args['pages'].split(','):
            numbers = list(map(int, chunk.split('-')))
            require(len(numbers) in (1,2) and 1 <= numbers[0] <= numbers[-1] <= count)
            for n in range(numbers[0], numbers[-1]+1):
                require(len(result.pages) < 500)
                result.pages.append(doc.pages[n-1])
    elif op == 'split':
        with zipfile.ZipFile(output,'w') as z:
            for n, pg in enumerate(doc.pages,1):
                part=pdf.Pdf.new()
                part.pages.append(pg)
                part.save('part.pdf')
                z.write('part.pdf', f'page-{n:03}.pdf')
        return
    elif op == 'turn':
        result = doc
        for pg in doc.pages:
            pg.rotate(int(args['angle']), relative=True)
    elif op == 'form':
        result = doc
        values = json.loads(args['values'])
        require(isinstance(values,dict) and values and '/XFA' not in doc.Root.AcroForm)
        for field in doc.Root.AcroForm.Fields:
            name = str(field.get('/T',''))
            if name in values:
                require(field.FT == pdf.Name.Tx and isinstance(values[name], str))
                field.V = pdf.String(values.pop(name))
                if '/AP' in field:
                    del field.AP
        require(not values)
        result.Root.AcroForm.NeedAppearances = True
        result.generate_appearance_streams()
    elif op in ('stamp','signature'):
        result = doc
        from reportlab.pdfbase.ttfonts import TTFont
        from reportlab.pdfbase import pdfmetrics
        pdfmetrics.registerFont(TTFont('Sans','/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf'))
        require(args['text'].strip() and len(args['text']) <= 80)
        for pg in result.pages:
            x,y,u,v=map(float,pg.mediabox)
            canvas = Canvas('stamp.pdf',pagesize=(u-x,v-y))
            canvas.setFillColorRGB(.75,.08,.10)
            canvas.setFont('Sans', min(16,(u-x)/len(args['text'])))
            canvas.drawCentredString((u-x)/2,20,args['text'])
            canvas.save()
            with pdf.open('stamp.pdf') as label:
                pg.add_overlay(label.pages[0])
    else:
        require(op in ('compact','repair'))
        result = doc
    result.save(output, recompress_flate=True, object_stream_mode=pdf.ObjectStreamMode.generate)



def pdf_rows(source, plain):
    """Group text boxes by baseline, then split contiguous columns by geometry.
    Fall back to plain lines for rotated, overlarge or malformed box data.
    """
    fallback = [
        [(re.split(r'\s{2,}', line.strip()), 11) for line in page.splitlines()]
        for page in plain.rstrip('\f').split('\f')
    ]
    try:
        from defusedxml import ElementTree as et
        import math
        run('pdftotext', '-bbox', '-enc', 'UTF-8', source, 'geometry.xhtml')
        path = Path('geometry.xhtml')
        if path.stat().st_size > 15000000:
            return fallback
        pages = et.fromstring(path.read_bytes()).findall('.//{*}page')
        if len(pages) != len(fallback):
            return fallback
        result = []
        for p, page in enumerate(pages):
            words = []
            for w in page.findall('.//{*}word'):
                x, y, end, bottom = (float(w.attrib[k]) for k in ('xMin', 'yMin', 'xMax', 'yMax'))
                require(all(math.isfinite(v) for v in (x,y,end,bottom)))
                require(end >= x and bottom >= y)
                if w.text:
                    words.append(((y+bottom)/2, x, end, bottom-y, w.text))
            grouped = []
            for w in sorted(words):
                if not grouped or abs(grouped[-1][0][0] - w[0]) > max(1, min(5,w[3]*.42)):
                    grouped.append([])
                grouped[-1].append(w)
            rows = []
            for line in grouped:
                height = max(max(w[3] for w in line), 4)
                cells = []
                prior = None
                for _, x, end, h, word in sorted(line, key=lambda v:v[1]):
                    if prior is None or x-prior > max(5, min(h,height)*.85):
                        cells.append([])
                    cells[-1].append(word)
                    prior = end
                rows.append(([' '.join(cell) for cell in cells],height))
            # Preserve the extraction order for right-to-left and mixed text.
            rtl = any(re.search('[\u0590-\u08ff]', w[-1]) for w in words)
            result.append(rows if rows and not rtl else fallback[p])
        return result
    except (ValueError, OSError, KeyError, et.ParseError, subprocess.TimeoutExpired):
        return fallback


def pdf_export(op, source, output):
    import csv
    from xml.sax.saxutils import escape
    import pikepdf
    with pikepdf.open(source) as doc:
        require(not doc.is_encrypted and 0 < len(doc.pages) <= 500)
    run('pdftotext', '-layout', '-enc', 'UTF-8', source, 'plain.txt')
    text = Path('plain.txt')
    require(text.stat().st_size <= 6000000)
    plain = text.read_text('utf-8')
    require(plain.strip())
    pages = pdf_rows(source, plain)
    if op == 'pdf_tables':
        # Never turn text from an untrusted PDF into spreadsheet formulas.
        with output.open('w', encoding='utf-8-sig', newline='') as target:
            writer = csv.writer(target)
            found = False
            for page in pages:
                for fields, _ in page:
                    if len(fields) > 1:
                        writer.writerow("'" + s if s.lstrip().startswith(('=', '+', '-', '@')) else s for s in fields)
                        found = True
            require(found)
        return
    def paragraph(value, height):
        text = escape(re.sub('[\x00-\x08\x0b\x0e-\x1f\ufffe\uffff]', '', value))
        size = min(64, max(16, round(height*2)))
        bold = '<w:b/>' if height > 15 else ''
        return ('<w:p><w:r><w:rPr>'+bold+'<w:sz w:val="'+str(size)+'"/></w:rPr>'
                '<w:t xml:space="preserve">'+text+'</w:t></w:r></w:p>').encode()
    with zipfile.ZipFile(output, 'w', zipfile.ZIP_DEFLATED) as z:
        z.writestr('[Content_Types].xml',
                   '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
                   '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>'
                   '<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>'
                   '</Types>')
        z.writestr('_rels/.rels',
                   '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
                   '<Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>'
                   '</Relationships>')
        with z.open('word/document.xml', 'w') as w:
            w.write(b'<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>')
            for i, page in enumerate(pages):
                if i:
                    w.write(b'<w:p><w:r><w:br w:type="page"/></w:r></w:p>')
                columns = 0
                for fields, size in page:
                    if columns and columns != len(fields):
                        w.write(b'</w:tbl><w:p/>')
                        columns = 0
                    if len(fields) < 2 or len(fields) > 32:
                        w.write(paragraph('  '.join(fields), size))
                        continue
                    if not columns:
                        columns = len(fields)
                        w.write(b'<w:tbl><w:tblPr><w:tblW w:w="5000" w:type="pct"/></w:tblPr>')
                        w.write(b'<w:tblGrid>'+b'<w:gridCol/>'*columns+b'</w:tblGrid>')
                    w.write(b'<w:tr>')
                    for value in fields:
                        w.write(b'<w:tc>'+paragraph(value, size)+b'</w:tc>')
                    w.write(b'</w:tr>')
                if columns:
                    w.write(b'</w:tbl><w:p/>')
            w.write(b'</w:body></w:document>')


def limit_size(args, source, output):
    units = {'KB':1000, 'MB':1000000, 'KiB':1024, 'MiB':1048576}
    limit = int(args['max']) * units[args['unit']]
    require(0 < limit <= 96 << 20)
    quality = {'High':82, 'Balanced':63, 'Compact':45}[args['quality']]
    trial = Path('trial'+output.suffix)

    selected = Path('quality')
    selected.write_text('0 0 0')

    def consider(mode, rate=0, edge=0):
        require(trial.stat().st_size > 0)
        if not output.exists() or trial.stat().st_size < output.stat().st_size:
            trial.replace(output)
            selected.write_text(f'{mode} {rate} {edge}')
        else:
            trial.unlink()
        return output.stat().st_size < limit

    if output.suffix == '.pdf':
        from io import BytesIO
        from PIL import Image
        import pikepdf as pdf
        Image.MAX_IMAGE_PIXELS = 24000000
        warnings.simplefilter('error', Image.DecompressionBombWarning)
        with pdf.open(source) as original:
            pages = len(original.pages)
            require(not original.is_encrypted and 0 < pages <= 500)
        shutil.copyfile(source, output)
        if output.stat().st_size < limit:
            return
        for level in dict.fromkeys((0, max(82, quality), quality)):
            with pdf.open(source) as doc:
                # Keep the text layer, vector content, annotations, existing
                # resolution and all pages. Never flatten the entire document.
                if level:
                    seen = set()
                    for page in doc.pages:
                        for image in page.images.values():
                            if image.objgen in seen or str(image.get('/Filter')) not in ('/DCTDecode','/FlateDecode'):
                                continue
                            seen.add(image.objgen)
                            if (str(image.get('/ColorSpace')) not in ('/DeviceRGB','/DeviceGray')
                                or image.get('/BitsPerComponent') != 8
                                or any(k in image for k in ('/SMask','/Mask','/Decode','/ImageMask'))
                                or int(image.Width) * int(image.Height) > 24000000):
                                continue
                            try:
                                bitmap = pdf.PdfImage(image).as_pil_image()
                                if bitmap.mode not in ('RGB','L'):
                                    continue
                                encoded = BytesIO()
                                bitmap.save(encoded, format='JPEG', quality=level, optimize=True)
                                if encoded.tell() < int(image.Length):
                                    image.write(encoded.getvalue(), filter=pdf.Name('/DCTDecode'))
                            except (ValueError, OSError, NotImplementedError, pdf.PdfError, RuntimeError):
                                continue
                doc.save(trial, recompress_flate=True, object_stream_mode=pdf.ObjectStreamMode.generate)
            with pdf.open(trial, attempt_recovery=False) as checked:
                require(len(checked.pages)==pages and not checked.is_encrypted)
            if consider(1, level):
                return
        return
    if output.suffix == '.jpg':
        from PIL import Image
        im = load_image(source)
        if source.suffix in ('.jpg','.jpeg'):
            shutil.copyfile(source, output)
            if output.stat().st_size < limit:
                return
        for edge, q in [(0, 91), (0, max(quality,76)), (0,quality),
                        (2400,quality), (1600,quality), (1024,quality)]:
            if edge and edge < {82:2400,63:1600,45:1024}[quality]:
                break
            if edge:
                if max(im.size) <= edge:
                    continue
                im.thumbnail((edge,edge), Image.Resampling.LANCZOS)
            im.save(trial, quality=q, optimize=True)
            with Image.open(trial) as check:
                check.load()
                require(check.size == im.size)
            if consider(2, q, max(im.size)):
                return
        return
    def probe(media):
        media_ops('inspect',{},[media],'probe.json')
        require(Path('probe.json').stat().st_size < 1000000)
        info = json.loads(Path('probe.json').read_text())
        return [s['codec_type'] for s in info['streams']],float(info['format']['duration'])

    video = output.suffix=='.mp4'
    require(video or output.suffix=='.mp3')
    tracks, seconds = probe(source)
    require(0 < seconds <= 7200 and set(tracks) <= {'audio','video'})
    require(tracks.count('video')==int(video) and (video or tracks==['audio']))
    if source.suffix==output.suffix:
        shutil.copyfile(source,output)
        if output.stat().st_size < limit:
            return
    minimum = {82:160,63:96,45:48}[quality]
    floor = {82:1600,63:650,45:280}[quality]
    audio_tracks = tracks.count('audio')
    tried = set()
    for scale in (0.95,0.8,0.0):
        budget = int(limit * 8 * scale / seconds / 1000)
        audio = minimum if video else min(256,max(minimum,budget))
        kbps = min(6000,max(floor,budget-audio_tracks*audio)) if video else 0
        if (audio,kbps) in tried:
            continue
        tried.add((audio,kbps))
        cmd = ['ffmpeg','-nostdin','-v','error','-xerror','-filter_threads',1,
               '-protocol_whitelist','file','-format_whitelist',
               'matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,avi,mp3,wav,flac,ogg,aac',
               '-threads',1,'-i',source,'-map','0','-threads',1]
        if video:
            cmd += ['-c:v','libx264','-preset','veryfast','-b:v',str(kbps)+'k',
                    '-vf',rf"scale=-2:min(ih\,{ {82:1080,63:720,45:480}[quality] }):force_divisible_by=2"]
        if audio_tracks:
            cmd += ['-c:a','aac' if video else 'libmp3lame','-b:a',str(audio)+'k']
        run(*cmd,trial)
        new_tracks,duration = probe(trial)
        require(new_tracks == tracks and abs(duration-seconds) < 1.0)
        if consider(3, audio if audio_tracks else 0, kbps):
            return


def timeline(source, output):
    # One sample strip per file. The editor can trim precisely even when the
    # player cannot decode the source. Never return tags, filenames or paths.
    import base64
    from array import array
    import sys
    media_ops('inspect', {}, [source], 'probe.json')
    require(Path('probe.json').stat().st_size < 1000000)
    info = json.loads(Path('probe.json').read_text())
    seconds = float(info['format']['duration'])
    require(0 < seconds <= 7200)
    tracks = info['streams']
    audio = any(s['codec_type']=='audio' for s in tracks)
    video = next((s for s in tracks if s['codec_type']=='video'
                  and not s.get('disposition', {}).get('attached_pic')), None)
    require(audio or video is not None)
    cmd = ['ffmpeg','-nostdin','-v','error','-xerror','-filter_threads',1,
           '-protocol_whitelist','file','-format_whitelist',
           'matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,avi,mp3,wav,flac,ogg,aac',
           '-threads',1,'-i',source,'-threads',1]
    peaks = []
    strip = ''
    if audio:
        # Bound disk and memory even when the container duration is inaccurate.
        run(*cmd,'-t',seconds,'-map','0:a:0','-vn','-ar',4000,'-ac',1,
            '-f','s16le','audio.pcm',timeout=11)
        path = Path('audio.pcm')
        samples = path.stat().st_size // 2
        require(0 < samples <= 28804000)
        with path.open('rb') as pcm:
            for n in range(256):
                count = (n+1)*samples//256 - n*samples//256
                chunk = array('h', pcm.read(count*2))
                if sys.byteorder != 'little':
                    chunk.byteswap()
                peaks.append(max(abs(min(chunk,default=0)),abs(max(chunk,default=0))))
        path.unlink()
    if video is not None:
        require(int(video['width'])*int(video['height']) <= 16777216)
        filt = (f"fps={10/seconds:.8f},scale=128:80:force_original_aspect_ratio=decrease,"
                "pad=128:80:(ow-iw)/2:(oh-ih)/2,tile=10x1")
        run(*cmd,'-t',seconds,'-map',f"0:{int(video['index'])}",'-an','-vf',filt,
            '-frames:v',1,'-q:v',4,'strip.jpg',timeout=12)
        raw = Path('strip.jpg').read_bytes()
        require(raw.startswith(b'\xff\xd8') and len(raw) <= 200000)
        strip = base64.b64encode(raw).decode('ascii')
    output.write_text(json.dumps({'seconds':seconds, 'peaks':peaks, 'strip':strip}))


def media_ops(op, args, files, output):
    source = files[0]
    # Only accept demuxers for standalone media. Disallow playlists, network
    # access, concat scripts and external streams even if a file is mislabeled.
    options = ['-protocol_whitelist','file','-format_whitelist',
               'matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,avi,mp3,wav,flac,ogg,aac,srt,webvtt,ass']
    if op=='inspect':
        run('ffprobe','-v','error',*options,'-show_format','-show_streams','-of','json',source,out=output)
        return
    cmd=['ffmpeg','-nostdin','-v','error','-xerror','-filter_threads',1,'-filter_complex_threads',1]
    if op in ('cut','poster'):
        cmd.extend(['-ss',int(args['start'])])
    for p in files:
        cmd.extend([*options,'-threads',1,'-i',p])
    if op == 'aax':
        # Accept clear, ordinary AAC only. Do not accept credentials or keys.
        require(len(files)==1 and source.suffix=='.aax' and output.suffix=='.mp3')
        require(args['bitrate'] in ('48','64','96','128'))
        run('ffprobe','-v','error',*options,'-show_streams','-of','json',source,out='streams.json')
        require(Path('streams.json').stat().st_size < 1 << 20)
        streams=json.loads(Path('streams.json').read_text())['streams']
        audio=next(s for s in streams if s.get('codec_type')=='audio')
        require(audio.get('codec_name')=='aac' and audio.get('codec_tag_string')=='mp4a')
        cmd.extend(['-map','0:a:0','-map_metadata','0','-map_chapters','0',
                    '-c:a','libmp3lame','-b:a',args['bitrate']+'k','-id3v2_version','3'])
        for s in streams:
            if s.get('disposition',{}).get('attached_pic') and s.get('codec_name') in ('mjpeg','png'):
                cmd.extend(['-map','0:'+str(int(s['index'])),'-c:v','copy','-disposition:v:0','attached_pic'])
                break
        run(*cmd,'-threads',1,output,timeout=170)
        return
    if op == 'mux':
        require(len(files)==2 and output.suffix=='.mkv' and files[1].suffix in ('.srt','.vtt','.ass'))
        run(*cmd,'-map','0:v:0','-map','0:a?','-map','1:s:0','-c','copy','-c:s','srt',
            '-map_metadata','-1','-map_chapters','-1',output)
        return
    if op=='join':
        require(2 <= len(files) <= 12)
        if output.suffix=='.mp4':
            join=''.join(f'[{n}:v:0][{n}:a:0]' for n in range(len(files)))
            cmd.extend(['-filter_complex',join+f'concat=n={len(files)}:v=1:a=1[v][a]','-map','[v]','-map','[a]'])
        else:
            join=''.join(f'[{n}:a:0]' for n in range(len(files)))
            cmd.extend(['-filter_complex',join+f'concat=n={len(files)}:v=0:a=1[a]','-map','[a]'])
    if op=='cut':
        cmd.extend(['-t',int(args['duration'])])
    if op=='poster':
        cmd.extend(['-frames:v',1,'-q:v',3])
    elif op=='subtitle':
        cmd.extend(['-map','0:s:0','-output_ts_offset',int(args['offset'])/1000])
    elif op == 'movie':
        height = int(args['scale'])
        require(height in (1080, 720, 480, 360) and output.suffix in ('.mp4', '.mkv', '.webm', '.mov'))
        cmd.extend(['-map', '0:v:0', '-map', '0:a:0?', '-vf',
                    f'scale=-2:trunc(min(ih\\,{height})/2)*2', '-pix_fmt', 'yuv420p'])
        if output.suffix == '.webm':
            cmd.extend(['-c:v', 'libvpx-vp9', '-deadline', 'realtime', '-cpu-used', 6, '-c:a', 'libopus'])
        else:
            cmd.extend(['-c:v', 'libx264', '-preset', 'veryfast', '-c:a', 'aac'])
            if output.suffix != '.mkv':
                cmd.extend(['-movflags', '+faststart'])
    elif output.suffix=='.mp4':
        require(op in ('cut','join','scrub','video'))
        cmd.extend(['-c:v','libx264','-preset','veryfast','-pix_fmt','yuv420p','-c:a','aac','-movflags','+faststart'])
        if op=='video':
            cmd.extend(['-vf',rf"scale=-2:min(ih\,{int(args['scale'])}):force_divisible_by=2"])
    else:
        require(op in ('cut','join','audio','normal','scrub'))
        cmd.extend(['-vn','-ar',int(args.get('rate',44100))])
        if op=='normal':
            cmd.extend(['-af',f"loudnorm=I={int(args['level'])}:TP=-1.5"])
    run(*cmd,'-map_metadata','-1','-map_chapters','-1','-threads',1,output)


def text_ops(op, args, files, output):
    import csv
    import unicodedata
    require(sum(p.stat().st_size for p in files) <= 6 << 20)
    content=files[0].read_text(encoding='utf-8-sig')
    if op=='unicode':
        content=unicodedata.normalize(args['mode'], content)
    elif op=='compare':
        import difflib
        require(len(files)==2)
        other=files[1].read_text(encoding='utf-8-sig')
        content='\n'.join(difflib.unified_diff(content.splitlines(),other.splitlines(),
                                              'first','second',lineterm='')) or 'Identical lines'
    elif op=='replace':
        require(args['find'] and content.count(args['find'])*len(args['replace']) < 16000000)
        content=content.replace(args['find'],args['replace'])
    elif op=='lines':
        content='\n'.join(dict.fromkeys(content.splitlines()))
    elif op=='count':
        content=json.dumps(dict(lines=len(content.splitlines()),words=len(content.split()),characters=len(content)),indent=2)
    elif op=='json':
        def unique(pairs):
            result = dict(pairs)
            require(len(result)==len(pairs))
            return result
        content=json.dumps(json.loads(content,object_pairs_hook=unique), ensure_ascii=False,allow_nan=False,indent=2)
    elif op=='xml':
        import defusedxml.ElementTree as safe
        from xml.etree import ElementTree as et
        root=safe.fromstring(content,forbid_dtd=True)
        et.indent(root)
        content=et.tostring(root,encoding='unicode')
    elif op=='csv':
        import io
        reader=csv.DictReader(io.StringIO(content),strict=True)
        names=reader.fieldnames
        require(names and all(names) and len(set(names))==len(names))
        cols=[x.strip() for x in args['columns'].split(',')] if args['columns'] else names
        require(len(cols)==len(set(cols)) and set(cols)<=set(names))
        rows=[]
        for row in reader:
            require(None not in row and None not in row.values())
            rows.append({k:row[k] for k in cols})
        if args['format']=='csv':
            with output.open('w',newline='') as out:
                writer=csv.DictWriter(out,fieldnames=cols)
                writer.writeheader()
                writer.writerows(rows)
            return
        content=json.dumps(rows,ensure_ascii=False,indent=2)
    elif op=='qr':
        import qrcode
        require(0 < len(content.encode()) <= 1800)
        qrcode.make(content).save(output)
        return
    else:
        raise ValueError()
    output.write_text(content)


def file_ops(op, files, output):
    import hashlib
    if op=='rename':
        files[0].rename(output)
    elif op in ('hash','duplicates'):
        sums = {}
        for n,p in enumerate(files,1):
            with p.open('rb') as f:
                digest = hashlib.file_digest(f, 'sha256').hexdigest()
            sums.setdefault(digest, []).append(n)
        output.write_text(digest+'\n' if op=='hash' else json.dumps(
            {'matching_input_numbers': {k:v for k,v in sums.items() if len(v)>1}}, indent=2))
    else:
        with zipfile.ZipFile(output,'w',compression=zipfile.ZIP_DEFLATED) as z:
            if op == 'zip':
                for n,f in enumerate(files,1):
                    z.write(f,f'file-{n:03}{f.suffix}')
                return
            require(op=='unzip')
            with zipfile.ZipFile(files[0]) as src:
                require(1 <= len(src.infolist()) <= 300)
                total=0
                for n, info in enumerate(src.infolist(), 1):
                    if info.is_dir():
                        continue
                    p=Path(info.filename)
                    total+=info.file_size
                    require(not p.is_absolute() and '..' not in p.parts and '\\' not in str(p) and
                            len(p.parts)<=6 and ((info.external_attr >>16)&0o170000) in (0,0o100000)
                            and not info.flag_bits & 1 and total <= 80<<20
                            and info.file_size <= 300*max(1,info.compress_size)
                            and p.suffix.lower() in {'.txt','.csv','.json','.xml','.md','.jpeg','.jpg',
                                '.webp','.png','.pdf','.tif','.wav','.mp3','.mp4','.srt','.vtt'})
                    name=re.sub(r'[^\w -]','_',p.stem)[:80]
                    with src.open(info) as stream, z.open(f'{n:03}-{name}{p.suffix}','w') as out:
                        shutil.copyfileobj(stream,out)
                require(z.namelist())


def render_office(source, output):
    # Inspect the package before opening it in a fresh headless profile.
    # Reject executable content, linked resources, remote templates and fields.
    from defusedxml import ElementTree
    from urllib.parse import unquote
    from pathlib import PurePosixPath
    word=source.suffix=='.docx'
    with zipfile.ZipFile(source) as archive:
        items=archive.infolist()
        names=set(archive.namelist())
        require(len(names)==len(items) and 0<len(items)<=4096)
        require(('word/document.xml' if word else 'content.xml') in names)
        require(sum(item.file_size for item in items)<=128<<20)
        for item in items:
            filename=item.filename.lower()
            require(not filename.startswith('/') and '\\' not in filename and '..' not in filename.split('/'))
            require(not item.flag_bits & 1 and item.file_size<=32<<20)
            require(not any(k in filename for k in ('vbaproject','embeddings/','activex/','basic/','scripts/','.bin','.exe','.dll','.jar','.class','.svg','.wmf','.emf')))
            if not filename.endswith(('.rels','.xml')):continue
            root=ElementTree.fromstring(archive.read(item),forbid_dtd=True)
            field=[]
            for node in root.iter():
                tag=node.tag.rsplit('}',1)[-1].lower()
                require(tag not in ('object','object-ole','oleobject','applet','event-listener','plugin','script','dde-connection','dde-source','section-source','file-name','altchunk'))
                if tag=='instrtext':field.append(node.text or '')
                for k,v in node.attrib.items():
                    a=k.rsplit('}',1)[-1].lower()
                    if a=='instr': field.append(v)
                    if a=='contenttype':require('macroenabled' not in v.lower())
                    if a not in ('href','target'):continue
                    if tag in ('a','relationship') and (tag=='a' or node.get('Type','').endswith('/hyperlink')) and v.lower().startswith(('https://','http://','mailto:')):continue
                    clean=unquote(v).strip()
                    require(not clean.startswith(('/','\\')) and ':' not in clean and '\\' not in clean and '..' not in PurePosixPath(clean).parts)
                if tag=='relationship' and node.get('TargetMode','').lower()=='external':
                    require(node.get('Type','').endswith('/hyperlink'))
            require(not re.search(r'DDE|INCLUDE|LINK\s+|DATABASE|IMPORT|FILENAME|MACROBUTTON',''.join(field),re.I))
    profile=Path('profile').absolute()
    (profile/'user').mkdir(parents=True)
    (profile/'user/registrymodifications.xcu').write_text(
        '<oor:items xmlns:oor="http://openoffice.org/2001/registry"><item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="MacroSecurityLevel" oor:op="fuse"><value>3</value></prop><prop oor:name="DisableMacrosExecution" oor:op="fuse"><value>true</value></prop></item></oor:items>')
    os.environ['SAL_USE_VCLPLUGIN']='svp'
    os.environ['MAX_CONCURRENCY']='2'
    run('/usr/lib/libreoffice/program/soffice.bin','-env:UserInstallation='+profile.as_uri(),
        '--headless','--nologo','--nodefault','--norestore','--nofirststartwizard',
        '--convert-to','pdf:writer_pdf_Export','--outdir',str(Path.cwd()),str(source.absolute()),accept=(0,81))
    result=source.with_suffix('.pdf')
    if not result.exists():
        run('/usr/lib/libreoffice/program/soffice.bin','-env:UserInstallation='+profile.as_uri(),
            '--headless','--nologo','--nodefault','--norestore','--nofirststartwizard',
            '--convert-to','pdf:writer_pdf_Export','--outdir',str(Path.cwd()),str(source.absolute()))
    import pikepdf
    with pikepdf.open(result) as pdf:
        require(0<len(pdf.pages)<=2000)
        for page in pdf.pages:
            if '/Annots' in page:del page['/Annots']
        pdf.save(output)


def document(op, args, source, output):
    if op=='document' and args['paper']=='Original' and source.suffix in ('.docx','.odt'):
        return render_office(source,output)
    # Extraction and explicit reflow avoid the office renderer.
    if source.suffix in ('.docx', '.odt'):
        from defusedxml import ElementTree
        word = source.suffix == '.docx'
        with zipfile.ZipFile(source) as doc:
            part = doc.getinfo('word/document.xml' if word else 'content.xml')
            require(0 < part.file_size <= 12 << 20)
            root = ElementTree.fromstring(doc.read(part), forbid_dtd=True)
        if op == 'tables':
            import csv
            rows=0
            with output.open('w',newline='',encoding='utf-8') as out:
                writer=csv.writer(out)
                for row in root.iter():
                    if row.tag.rsplit('}',1)[-1] not in ('tr','table-row'):
                        continue
                    values=[]
                    for cell in row:
                        if cell.tag.rsplit('}',1)[-1] in ('tc','table-cell','covered-table-cell'):
                            v=''.join(cell.itertext()).strip()
                            values.append("'"+v if v.startswith(('=','+','-','@')) else v)
                    if values:
                        rows+=1
                        writer.writerow(values)
            require(rows>0)
            return
        paragraphs = []
        for node in root.iter():
            if node.tag.rsplit('}', 1)[-1] not in ('p', 'h'):
                continue
            if word:
                parts = {'tab': '    ', 'br': '\n'}
                paragraphs.append(''.join((child.text or '') if tag == 't' else parts.get(tag, '')
                    for child in node.iter() for tag in [child.tag.rsplit('}', 1)[-1]]))
            else:
                paragraphs.append(''.join(node.itertext()))
        content = '\n'.join(paragraphs)
    else:
        require(source.suffix in ('.txt', '.md') and source.stat().st_size <= 3 << 20)
        content = source.read_text(encoding='utf-8-sig')
    require(0 < len(content.strip()) <= 3 << 20)
    if op == 'doc_text':
        output.write_text(content, encoding='utf-8')
        return
    from reportlab.lib.pagesizes import A4, letter
    from reportlab.pdfbase.ttfonts import TTFont
    from reportlab.pdfbase.pdfmetrics import registerFont, stringWidth
    from reportlab.pdfgen.canvas import Canvas
    registerFont(TTFont('Body', '/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf'))
    size = A4 if args['paper'] == 'A4' else letter
    page = Canvas(str(output), pagesize=size, pageCompression=1)
    y = size[1] - 54
    page.setFont('Body', 11)
    for text in content.expandtabs(4).splitlines():
        start = 0
        while True:
            if y < 54:
                page.showPage()
                page.setFont('Body', 11)
                y = size[1] - 54
            width = 0
            end = start
            last_space = None
            while end < len(text):
                ch = text[end]
                width += stringWidth(ch, 'Body', 11)
                if width > size[0] - 108:
                    end = last_space or max(start + 1, end)
                    break
                if ch == ' ' and end > start:
                    last_space = end
                end += 1
            page.drawString(54, y, text[start:end])
            y -= 16
            if end >= len(text):
                break
            start = end
            while start < len(text) and text[start].isspace():
                start += 1
            if start == len(text):
                break
        y -= 5
    page.save()


if __name__=='__main__':
    op, args, files, ext=read_packet()
    sandbox(op=='document' and args.get('paper')=='Original' and files[0].suffix in ('.docx','.odt'),op=='aax')
    require(re.fullmatch('[a-z0-9]{1,10}',ext))
    output=Path('out.'+ext)
    if op=='timeline':
        timeline(files[0],output)
    elif op=='size_limit':
        limit_size(args,files[0],output)
    elif op in ('pdf_word','pdf_tables'):
        pdf_export(op,files[0],output)
    elif op in ('orient','clean','crop','resize','rotate','image','thumb','sheet','strip','metadata','scan','cutout','palette','target'):
        image_ops(op,args,files,output)
    elif op in ('image_pdf','pdf_images','ocr','text','preview','merge','split','turn','repair','compact','pages','form','stamp','signature','redact','redactview'):
        pdf_ops(op,args,files,output)
    elif op == 'doc_diff':
        require(len(files)==2)
        texts=[Path('first.txt'),Path('second.txt')]
        for source,dest in zip(files,texts):
            document('doc_text',{},source,dest)
        text_ops('compare',{},texts,output)
    elif op in ('document', 'doc_text','tables'):
        document(op, args, files[0], output)
    elif op in ('cut','join','movie','video','audio','normal','subtitle','poster','inspect','scrub','aax','mux'):
        media_ops(op,args,files,output)
    elif op in ('rename','hash','duplicates','zip','unzip'):
        file_ops(op,files,output)
    else:
        text_ops(op,args,files,output)
    output.rename('result')
