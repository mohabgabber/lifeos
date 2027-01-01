// Run with the project's Node and JDK. Uses synthetic data only.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { webcrypto } from 'node:crypto'

const android = fileURLToPath(
  new URL(
    '../app/android/app/src/main/java/co/gabber/expenseledger/LocalArchive.java',
    import.meta.url,
  ),
)
const dir = mkdtempSync(join(tmpdir(), 'lifeos-test-'))
const harness = join(dir, 'Interop.java')
const password = 'Example فقط 123 🌿'

// Independent Web Crypto fixture for the documented LOSV1 format. The
// production implementation being checked is Android's LocalArchive.
const magic = Buffer.from('LOSV1')
const { subtle } = webcrypto
const passwordKey = await subtle.importKey('raw', Buffer.from(password), 'PBKDF2', false, ['deriveKey'])
async function transform(input, open) {
  if (open) {
    assert.ok(input.length >= 49)
    assert.deepEqual(input.subarray(0, 5), magic)
  }
  const salt = open ? input.subarray(5, 21) : webcrypto.getRandomValues(new Uint8Array(16))
  const iv = open ? input.subarray(21, 33) : webcrypto.getRandomValues(new Uint8Array(12))
  const key = await subtle.deriveKey(
    { name: 'PBKDF2', salt, iterations: 600000, hash: 'SHA-256' },
    passwordKey,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  )
  const algorithm = { name: 'AES-GCM', iv, additionalData: magic, tagLength: 128 }
  if (open) return Buffer.from(await subtle.decrypt(algorithm, key, input.subarray(33)))
  return Buffer.concat([magic, salt, iv, Buffer.from(await subtle.encrypt(algorithm, key, input))])
}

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
  execFileSync('javac', ['-encoding', 'UTF-8', '-d', dir, android, harness])
  for (const source of [
    Buffer.from('Example عربي 🏡\\0 hello'),
    Buffer.alloc(0),
    Buffer.from(Array.from({ length: 65537 }, (_, i) => i % 256)),
  ]) {
    const web = await transform(source, false)
    const phone = execFileSync(
      'java',
      ['-cp', dir, 'Interop', Buffer.from(password).toString('base64')],
      { input: web },
    )
    assert.notDeepEqual(phone, web)
    assert.deepEqual(await transform(phone, true), source)
    phone[phone.length - 1] ^= 1
    await assert.rejects(transform(phone, true), { name: 'OperationError' })
  }
  console.log(
    'Web Crypto fixture to Android archive code and back passed for Unicode, empty and binary inputs. Both rejected modified data.',
  )
} finally {
  rmSync(dir, { recursive: true, force: true })
}
