part of 'learning.dart';

const _studyLimit = 128 << 20;
String _courseBytes(int n) => n < 1024
    ? '$n B'
    : n < 1048576
    ? '${(n / 1024).toStringAsFixed(1)} KiB'
    : '${(n / 1048576).toStringAsFixed(1)} MiB';

int courseFileTotal(Iterable<Map<String, dynamic>> files) =>
    files.fold<int>(0, (n, f) => n + (f['size'] as int));
bool matchesCourseTicket(Json file, Json ticket) =>
    ticket['file'] == file['id'] &&
    file['mime'] == ticket['mime'] &&
    ticket['size'] == file['size'] &&
    ticket['key'] is String &&
    ticket['key'].isNotEmpty &&
    file['size'] > 0 &&
    RegExp(r'^[a-f0-9]{64}$').hasMatch(file['checksum'] ?? '');

extension _OfflineLessons on _LearningState {
  List<Json> get assets => rows(state['assets']);
  void clearDownloads() {
    pdfSlot = null;
    offline.clear();
    downloads.clear();
    pinned = false;
  }

  Future<Uint8List> cachedDocument(Json file) async {
    final loaded = BytesBuilder(copy: false);
    final store = await courseDisk();
    await for (final part in store.read(
      file,
      0,
      file['size'],
      () => active && !room.expired,
    )) {
      loaded.add(part);
    }
    return loaded.takeBytes();
  }

  Future<void> saveMedia(String slot) => saveWindows(state, slot: slot);
  Widget courseFiles() => windowsFiles();
}
