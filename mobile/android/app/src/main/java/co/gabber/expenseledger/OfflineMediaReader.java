package co.gabber.expenseledger;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.GeneralSecurityException;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;

/** One authenticated block per open file. Short reads are only for real EOF. */
final class OfflineMediaReader implements AutoCloseable {
    private final File directory;
    private final long length;
    private final int blockSize;
    private final byte[] key;
    private long cached = -1;
    private byte[] plain = new byte[0];

    OfflineMediaReader(File directory, long length, int blockSize, byte[] key) {
        this.directory = directory;
        this.length = length;
        this.blockSize = blockSize;
        this.key = key;
    }

    int read(long offset, int requested, byte[] output) throws IOException, GeneralSecurityException {
        if (offset < 0 || requested < 0 || requested > output.length) throw new IOException("Invalid range");
        if (offset >= length) return 0;
        int count = (int) Math.min(length - offset, requested);
        int done = 0;
        while (done < count) {
            long index = (offset + done) / blockSize;
            if (index != cached) {
                close();
                int expected = (int) Math.min(blockSize, length - index * blockSize);
                File block = new File(directory, Long.toString(index));
                if (block.length() != expected + 28) throw new IOException("Incomplete download");
                byte[] bytes = Files.readAllBytes(block.toPath());
                if (bytes.length != expected + 28) throw new IOException("Block changed");
                Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
                cipher.init(Cipher.DECRYPT_MODE, new SecretKeySpec(key, "AES"),
                        new GCMParameterSpec(128, bytes, 0, 12));
                cipher.updateAAD((directory.getName() + "/" + index).getBytes(StandardCharsets.UTF_8));
                plain = cipher.doFinal(bytes, 12, bytes.length - 12);
                cached = index;
            }
            int start = (int) ((offset + done) % blockSize);
            int n = Math.min(count - done, plain.length - start);
            System.arraycopy(plain, start, output, done, n);
            done += n;
        }
        return done;
    }

    @Override public void close() {
        Arrays.fill(plain, (byte) 0);
        cached = -1;
        plain = new byte[0];
    }
}
