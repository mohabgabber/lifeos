package co.gabber.expenseledger;

import java.nio.file.*;
import java.security.SecureRandom;
import java.util.Arrays;
import javax.crypto.*;
import javax.crypto.spec.SecretKeySpec;

public final class OfflineMediaReadTest {
    public static void main(String[] args) throws Exception {
        int size = 1048576;
        Path dir = Files.createTempDirectory("offline-audio");
        byte[] source = new byte[3 * size + 37], key = new byte[32];
        new SecureRandom().nextBytes(source);
        new SecureRandom().nextBytes(key);
        try (var reader = new OfflineMediaReader(dir.toFile(), source.length, size, key)) {
            for (int i = 0; i < 4; i++) {
                Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
                cipher.init(Cipher.ENCRYPT_MODE, new SecretKeySpec(key, "AES"));
                cipher.updateAAD((dir.getFileName() + "/" + i).getBytes(java.nio.charset.StandardCharsets.UTF_8));
                byte[] encrypted = cipher.doFinal(source, i * size, Math.min(size, source.length - i * size));
                Path p = dir.resolve(Integer.toString(i));
                Files.write(p, cipher.getIV());
                Files.write(p, encrypted, StandardOpenOption.APPEND);
            }
            byte[] out = new byte[131071];
            for (int offset = 0; offset < source.length; offset += out.length) {
                int n = reader.read(offset, out.length, out);
                if (n != Math.min(out.length, source.length - offset) ||
                    !Arrays.equals(source, offset, offset+n, out, 0, n)) throw new AssertionError(offset);
            }
            if (reader.read(source.length, 1, out) != 0) throw new AssertionError("EOF");
            if (reader.read(size-1, 3, out) != 3 || out[1] != source[size]) throw new AssertionError("seek");
            byte[] broken = Files.readAllBytes(dir.resolve("2"));
            broken[99] ^= 1;
            Files.write(dir.resolve("2"), broken);
            try {
                reader.read(2L*size-1, 3, out);
                throw new AssertionError("Accepted corrupt block");
            } catch (AEADBadTagException expected) { }
        } finally {
            for (int i = 0; i < 4; i++) Files.deleteIfExists(dir.resolve(Integer.toString(i)));
            Files.delete(dir);
        }
    }
}
