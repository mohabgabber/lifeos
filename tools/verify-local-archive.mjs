// Run with the project's Node and JDK. Uses synthetic data only.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { localArchive } from '../web/src/toolboxLocal.ts'

const android = fileURLToPath(
  new URL(
    '../mobile/android/app/src/main/java/co/gabber/expenseledger/LocalArchive.java',
    import.meta.url,
  ),
)
const dir = mkdtempSync(join(tmpdir(), 'lifeos-test-'))
const harness = join(dir, 'Interop.java')
const password = 'Example فقط 123 🌿'
globalThis.window = { crypto: globalThis.crypto }
try {
  writeFileSync(
    harness,
    `
import co.gabber.expenseledger.LocalArchive;
import java.util.Base64;
import java.security.GeneralSecurityException;
public class Interop {
 public static void main(String[] args) throws Exception {
    byte[] input=System.in.readAllBytes();
    char[] password=new String(Base64.getDecoder().decode(args[0]),"UTF-8").toCharArray();
    byte[] plain=LocalArchive.transform(input,password,true);
    input[input.length-1]^=1;
    try{
        LocalArchive.transform(input,password,true);
        throw new AssertionError("Tampering went undetected");
    }catch(GeneralSecurityException ok){}
    System.out.write(LocalArchive.transform(plain,password,false));
    System.out.flush();
 }
}
`,
  )
  execFileSync('javac', ['-d', dir, android, harness])
  for (const source of [
    Buffer.from('Example عربي 🏡\\0 hello'),
    Buffer.alloc(0),
    Buffer.from(Array.from({ length: 65537 }, (_, i) => i % 256)),
  ]) {
    const file = new File([source], 'sample.zip')
    const web = Buffer.from(await (await localArchive(file, password, false)).arrayBuffer())
    const phone = execFileSync(
      'java',
      ['-cp', dir, 'Interop', Buffer.from(password).toString('base64')],
      { input: web },
    )
    assert.notDeepEqual(phone, web)
    const result = await localArchive(new File([phone], 'sample.zip.los'), password, true)
    assert.deepEqual(Buffer.from(await result.arrayBuffer()), source)
    phone[phone.length - 1] ^= 1
    await assert.rejects(localArchive(new File([phone], 'damaged.los'), password, true))
  }
  console.log(
    'Browser to Android archive code and back passed for Unicode, empty and binary inputs. Both rejected modified data.',
  )
} finally {
  rmSync(dir, { recursive: true, force: true })
}
