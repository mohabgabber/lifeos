part of 'learning.dart';

bool retiredArticleKey(String key) =>
    RegExp(r'^academy-wiki-[a-f0-9]{64}$').hasMatch(key);

Future<void> clearRetiredAcademyArticles() async {
  try {
    const marker = 'academy.article-cleanup.v1';
    final storage = LedgerApi.storage;
    if (await storage.read(key: marker) != null) return;
    final entries = await storage.readAll();
    var count = 0, bytes = 0;
    for (final entry in entries.entries) {
      if (!retiredArticleKey(entry.key)) continue;
      bytes += utf8.encode(entry.value).length;
      count++;
      await storage.delete(key: entry.key);
      if (await storage.read(key: entry.key) != null) return;
    }
    // No account IDs, article titles, contents or storage keys in diagnostics.
    await storage.write(
      key: marker,
      value: jsonEncode({
        'keysBefore': count,
        'payloadBytesBefore': bytes,
        'keysAfter': 0,
        'payloadBytesAfter': 0,
      }),
    );
  } catch (_) {
    /* Locked secure storage will be retried next launch. */
  }
}
