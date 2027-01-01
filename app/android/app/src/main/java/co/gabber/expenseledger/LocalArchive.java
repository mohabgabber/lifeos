package co.gabber.expenseledger;

import java.security.GeneralSecurityException;
import java.security.SecureRandom;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.SecretKeyFactory;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.PBEKeySpec;
import javax.crypto.spec.SecretKeySpec;

/** LOSV1 envelope checked by app/tool/verify-local-archive.mjs. No staged plaintext files. */
public final class LocalArchive {
    private LocalArchive() {}
    private static final byte[] MAGIC = { 'L', 'O', 'S', 'V', '1' };
    private static final int HEADER = 33;
    private static final int TAG = 16;
    private static final int MAX_FILE = 10 * 1024 * 1024;

    public static byte[] transform(byte[] input, char[] password, boolean open)
            throws GeneralSecurityException {
        if (password.length < 12 || input.length > MAX_FILE - (open ? 0 : HEADER + TAG)) {
            throw new GeneralSecurityException();
        }
        if (open && (input.length < HEADER + TAG ||
                !Arrays.equals(MAGIC, Arrays.copyOf(input, MAGIC.length)))) {
            throw new GeneralSecurityException();
        }
        byte[] salt = new byte[16];
        byte[] iv = new byte[12];
        if (open) {
            System.arraycopy(input, MAGIC.length, salt, 0, salt.length);
            System.arraycopy(input, MAGIC.length + salt.length, iv, 0, iv.length);
        } else {
            SecureRandom random = new SecureRandom();
            random.nextBytes(salt);
            random.nextBytes(iv);
        }
        PBEKeySpec spec = new PBEKeySpec(password, salt, 600000, 256);
        byte[] keyBytes = null;
        try {
            keyBytes = SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256")
                    .generateSecret(spec).getEncoded();
            Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(open ? Cipher.DECRYPT_MODE : Cipher.ENCRYPT_MODE,
                    new SecretKeySpec(keyBytes, "AES"), new GCMParameterSpec(128, iv));
            cipher.updateAAD(MAGIC);
            if (open) return cipher.doFinal(input, HEADER, input.length - HEADER);
            byte[] result = new byte[HEADER + input.length + TAG];
            System.arraycopy(MAGIC, 0, result, 0, MAGIC.length);
            System.arraycopy(salt, 0, result, MAGIC.length, salt.length);
            System.arraycopy(iv, 0, result, MAGIC.length + salt.length, iv.length);
            cipher.doFinal(input, 0, input.length, result, HEADER);
            return result;
        } finally {
            spec.clearPassword();
            if (keyBytes != null) Arrays.fill(keyBytes, (byte) 0);
        }
    }
}
