import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

/// Flutter derives storage IDs from the entire chain of PageStorageKeys.
/// An expansion tile in a keyed list can inherit the list's key. Sharing that
/// slot makes a later rebuild cast an offset to a bool, or vice versa.
class LifePageStorage extends StatefulWidget {
  const LifePageStorage({super.key, required this.child});
  final Widget child;

  @override
  State<LifePageStorage> createState() => _LifePageStorageState();
}

class _LifePageStorageState extends State<LifePageStorage> {
  final bucket = _LifeBucket();

  @override
  Widget build(BuildContext context) =>
      PageStorage(bucket: bucket, child: widget.child);
}

class _LifeBucket extends PageStorageBucket {
  final _tiles = PageStorageBucket();

  // Unkeyed tiles must not inherit a sibling's selection on remount.
  bool _keyed(BuildContext context) =>
      context.widget.key is PageStorageKey ||
      context.findAncestorWidgetOfExactType<ExpansionTile>()?.key
          is PageStorageKey;

  @override
  dynamic readState(BuildContext context, {Object? identifier}) {
    if (identifier == null && context.widget is Expansible) {
      return _keyed(context) ? _tiles.readState(context) : null;
    }
    return super.readState(context, identifier: identifier);
  }

  @override
  void writeState(BuildContext context, dynamic data, {Object? identifier}) {
    if (identifier == null && context.widget is Expansible) {
      if (_keyed(context)) _tiles.writeState(context, data);
      return;
    }
    super.writeState(context, data, identifier: identifier);
  }
}

// This is also used in detached panes and prompts. Never show exception text,
// navigate around a lock, recreate the session, or repeat a network action.
Widget lifeViewFailure(FlutterErrorDetails _) => const _RetryView();

class _RetryView extends StatelessWidget {
  const _RetryView();

  @override
  Widget build(BuildContext context) {
    void retry() {
      if (!context.mounted) return;
      // Lazy lists catch errors in the item builder before inserting their
      // paint/semantics wrappers. Rebuild the delegate in that case.
      Element? target;
      context.visitAncestorElements((element) {
        target ??= element;
        if (element is SliverMultiBoxAdaptorElement) {
          target = element;
          return false;
        }
        final parent = target!.widget;
        return parent is RepaintBoundary ||
            parent is IndexedSemantics ||
            parent is KeyedSubtree;
      });
      target?.markNeedsBuild();
    }

    return Directionality(
      textDirection: TextDirection.ltr,
      child: Semantics(
        button: true,
        label: 'Unable to display this view. Try again',
        excludeSemantics: true,
        onTap: retry,
        child: Focus(
          onKeyEvent: (_, event) {
            if (event is KeyDownEvent &&
                (event.logicalKey == LogicalKeyboardKey.enter ||
                    event.logicalKey == LogicalKeyboardKey.space)) {
              retry();
              return KeyEventResult.handled;
            }
            return KeyEventResult.ignored;
          },
          child: Builder(
            builder: (context) {
              final focused = Focus.of(context).hasFocus;
              return GestureDetector(
                onTap: retry,
                behavior: HitTestBehavior.opaque,
                child: Center(
                  widthFactor: 1,
                  heightFactor: 1,
                  child: FittedBox(
                    fit: BoxFit.scaleDown,
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        color: const Color(0xff163b3b),
                        borderRadius: BorderRadius.circular(16),
                        border: Border.all(
                          color: focused
                              ? Colors.white
                              : const Color(0xff40867d),
                          width: 2,
                        ),
                      ),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 20,
                          vertical: 14,
                        ),
                        child: RichText(
                          textAlign: TextAlign.center,
                          text: const TextSpan(
                            text: 'Couldn’t display this view\n',
                            style: TextStyle(
                              color: Colors.white,
                              fontSize: 15,
                              height: 1.5,
                            ),
                            children: [
                              TextSpan(
                                text: 'Try again',
                                style: TextStyle(
                                  color: Color(0xff93f0d4),
                                  fontWeight: FontWeight.bold,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
              );
            },
          ),
        ),
      ),
    );
  }
}
