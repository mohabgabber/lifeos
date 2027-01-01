part of 'hobbies.dart';

// Extra chapters are opt-in at the save format level. Earlier saves retain
// their original scene order, solved evidence, route and ending.
const _extraCases = <String, List<CampaignScene>>{
  'radio': [
    CampaignScene(
      'frequency',
      'An auxiliary key clicks under the failed circuit. The operator repeats · —   /   — —. The station log uses A for auxiliary, M for mobile and K for keeper.',
      'Decode the two letters in transmission order.',
      ['K', 'A', 'M'],
      [1, 2],
      'A has two unequal pulses. M has two long ones.',
      'The short-long pair is A. Two long pulses give M. Read AM, the mobile auxiliary relay.',
      'AM · portable relay',
    ),
    CampaignScene(
      'rendezvous',
      'The relay car left the harbour at 21:14. The keeper can hold the gate until 21:24. The east cut takes 4 minutes, the ferry takes 9 and the footpath takes 7.',
      'The launch will reach the east cut at 21:19. Which route gets you there before it arrives?',
      ['Ferry', 'East cut', 'Footpath'],
      [1],
      'The first deadline is the launch.',
      'At 21:18 only the four-minute route arrives before the launch. The open gate gives you a second option.',
      'One minute to send a warning',
    ),
  ],
  'keeper': [
    CampaignScene(
      'register',
      'The keeper sends the shelter manifest. It lists six locals and two deckhands. The first two boats have landed, each with three passengers.',
      'The two deckhands were on the second boat. Who remains at the gate?',
      ['Two locals', 'Two deckhands', 'One of each'],
      [0],
      'The deckhands have arrived.',
      'Six of eight people landed, including both deckhands. Only two locals remain.',
      'Two locals waiting',
    ),
    CampaignScene(
      'gate-proof',
      'One of the two locals hands you a gate pass. Its number starts with the mobile relay letters, followed by the total number evacuated.',
      'Reconstruct the pass with the two letters and one number.',
      ['K', '8', 'A', '6', 'M'],
      [2, 4, 1],
      'Check the auxiliary transmission in the case file.',
      'The portable relay used AM. The shelter received all eight people. AM8 opens the operator log.',
      'AM8 · operator log',
    ),
  ],
  'wake': [
    CampaignScene(
      'wake-route',
      'The 21:26 photograph shows the launch pointing east. Nine minutes earlier the courier dropped an orange float. The rescue crew saw it two minutes later.',
      'Build the chronology.',
      ['21:19 sighting', '21:26 relay', '21:17 float'],
      [2, 0, 1],
      'Subtract nine, then add two.',
      'The float dropped at 21:17. The crew saw it at 21:19 and the relay appeared seven minutes later.',
      'Relay trail reconstructed',
    ),
    CampaignScene(
      'wake-proof',
      'A relay serial is the station call sign, followed by the minute of the third flash. The receiver accepts two letters and a number.',
      'Rebuild the identifier from your earlier interception.',
      ['26', 'M', 'A', 'K', '14'],
      [3, 2, 0],
      'Use the interrupted harbour message, not the auxiliary circuit.',
      'The harbour call sign was KA. The third flash came at minute 26. KA26 matches the relay plate.',
      'KA26 · staged signal',
    ),
  ],
  'ruins': [
    CampaignScene(
      'delta-chart',
      'The shrine at (3,2) casts a line to an old canal two squares west and two north. The canal now lies under sand.',
      'Place a marker at the old channel.',
      ['(1,4)', '(2,3)', '(4,1)'],
      [0],
      'West reduces the first coordinate.',
      'Subtract two from three, then add two to two. The buried channel crosses (1,4).',
      'Old canal · (1,4)',
    ),
    CampaignScene(
      'layers',
      'A spring covered the old canal. A causeway was laid over that spring. A later flood left a fine layer on top of the road.',
      'Sort the surviving layers from oldest to newest.',
      ['Silt', 'Causeway', 'Canal', 'Spring'],
      [2, 3, 1, 0],
      'The canal predates the spring.',
      'The spring covered the channel, the road crossed it and the flood laid silt over the road.',
      'The last flood came after the road',
    ),
  ],
  'ridge': [
    CampaignScene(
      'sighting',
      'From the six-metre mark, the lens casts a shadow three metres east. The lost gate stands symmetrically opposite that shadow across the lens.',
      'Which mark hides the hinge?',
      ['3 m', '6 m', '9 m'],
      [0],
      'Mirror a distance of three.',
      'Nine is three beyond the lens. Moving three in the opposite direction gives three.',
      'West hinge',
    ),
    CampaignScene(
      'lens-code',
      'The upper chamber shows four symbols numbered 2, 4, 6 and 8. Align the two symbols whose midpoint is the west hinge.',
      'Choose them from low to high.',
      ['8', '4', '2', '6'],
      [2, 1],
      'The hinge is at three.',
      'Two and four are equidistant from three. The lens projects the upper city.',
      'Tower projection',
    ),
  ],
  'well': [
    CampaignScene(
      'gauge',
      'The first blue carving lies at six. Water marks occur every six tiles. A stairwell opens at the third such mark.',
      'Choose the stair tile.',
      ['12', '18', '24'],
      [1],
      'Count the first mark as one.',
      'The three marks are six, twelve and eighteen.',
      'Stair at 18',
    ),
    CampaignScene(
      'exit-flood',
      'A red band at tile 19 is above the highest flood line. The stair is at 18. At the peak, tile 18 is just submerged.',
      'Which claim is supported by the evidence?',
      [
        'The stair flooded',
        'The entire city drowned',
        'The flood had no effect',
      ],
      [0],
      'Avoid a claim about the whole city.',
      'The submerged stair and dry band place a bound on the water. They do not establish casualties.',
      'A high-water boundary',
    ),
  ],
  'gallery': [
    CampaignScene(
      'rehearsal',
      'The paper crown rises on the fourth beat. Each beat lasts six seconds. Start at the first bell, wait two beats, then send the rose.',
      'Mark the release time after the first bell.',
      ['6 s', '12 s', '18 s', '24 s'],
      [1],
      'Use two complete beats.',
      'Two six-second beats give twelve seconds. The rose has another twelve to travel.',
      'Rose cue at 12 s',
    ),
    CampaignScene(
      'cue-sheet',
      'At the rehearsal, the first chime is second 0. The blue curtain falls at second 6. The rose rises next. The paper crown moves on the double bell.',
      'Set the stage cues from first to last.',
      ['Rose', 'Double bell', 'Blue curtain', 'First chime'],
      [3, 2, 0, 1],
      'Use the saved release time.',
      'The cues occur at seconds 0, 6, 12 and 24. The stage is ready for the final round.',
      'Final round · 24 seconds',
    ),
  ],
  'bridge': [
    CampaignScene(
      'knots',
      'You took the six-second bridge. A stagehand warns that the last knot needs two extra seconds. One practice knot can be skipped.',
      'Fit the largest possible number of three-second knots, including the longer last knot, before the bell.',
      ['4', '5', '6'],
      [1],
      'Reserve two seconds before dividing.',
      'The bridge leaves eighteen seconds. Five knots cost seventeen including the extra two.',
      'One second to spare',
    ),
    CampaignScene(
      'repair-knot',
      'The skipped practice knot hangs ready from rehearsal. Clip it onto the five completed knots before the bell.',
      'A clip takes one second. At which second does the rose land?',
      ['23', '24', '25'],
      [1],
      'Add the crossing, revised knot work and clip.',
      'Six plus seventeen plus one brings the sixth knot into place at exactly twenty-four.',
      'Sixth knot clipped at the bell',
    ),
  ],
  'arcade': [
    CampaignScene(
      'square',
      'An engraving on the silver rose reads 25. Five petals open one each second. The arcade used fifteen of your twenty-four seconds.',
      'After all petals open, how much time remains?',
      ['4 s', '5 s', '9 s'],
      [0],
      'Subtract both the walk and opening time.',
      'Twenty-four minus fifteen minus five leaves four.',
      'Four seconds for the plinth',
    ),
    CampaignScene(
      'silver',
      'The plinth has three actions. Seat the stem before turning the latch. Release the flower last. Durations are two, one and one seconds respectively.',
      'Set the only sequence that completes in four seconds.',
      ['Latch', 'Release', 'Stem'],
      [2, 0, 1],
      'Start with the two-second action.',
      'Stem, latch and release fill the remaining four seconds in the required order.',
      'Rose secure at the bell',
    ),
  ],
  'orbit': [
    CampaignScene(
      'buffer',
      'Life support runs at forty units. A surge will add five more for one minute. Steering and shielding need forty combined.',
      'With the surge active, set the recovery draw without exceeding 100 units.',
      ['20', '10', '15', '25'],
      [2],
      'The reserve is smaller during the surge.',
      'Forty-five plus forty consumes eighty-five. Fifteen remain until the surge passes.',
      'Surge cleared without shutdown',
    ),
    CampaignScene(
      'flight-plan',
      'The pod is three flight-hours away. Seven hours of fuel must remain for orbital insertion and two for an emergency.',
      'What is the minimum operating time needed for all three requirements?',
      ['10 h', '12 h', '14 h'],
      [1],
      'Count the emergency reserve exactly once.',
      'Three plus seven plus two gives twelve hours. Rescuing a third person may use the entire margin.',
      'Minimum reserve · 12 hours',
    ),
  ],
  'arm': [
    CampaignScene(
      'third-seat',
      'The rescued pilot shares your oxygen. Inbound manoeuvres use three hours and insertion uses seven.',
      'How much of the twelve-hour reserve remains after both legs?',
      ['1 h', '2 h', '3 h'],
      [1],
      'Use the three-person reserve.',
      'Ten hours spent leaves exactly two for emergencies.',
      'Emergency reserve intact',
    ),
    CampaignScene(
      'return-stars',
      'The array is dark. Manual navigation takes one hour. A storm would consume the other hour. The pilot can navigate while insertion runs.',
      'Which plan retains both hours for emergencies?',
      [
        'Navigate during insertion',
        'Delay insertion by an hour',
        'Wait for the storm',
      ],
      [0],
      'Overlap a task with the flight.',
      'The pilot can work during the seven-hour insertion. The crew keeps the full two-hour reserve.',
      'Manual navigation completed',
    ),
  ],
  'array': [
    CampaignScene(
      'relay-hop',
      'The restored relay sits 1,200,000 km away. A tug must acknowledge two full message exchanges before it can depart.',
      'At eight seconds per round trip, how long do acknowledgements take?',
      ['8 s', '16 s', '32 s'],
      [1],
      'Eight seconds already covers both directions.',
      'Two eight-second exchanges occupy sixteen seconds.',
      'Tug acknowledged',
    ),
    CampaignScene(
      'tug',
      'The array can send only three commands. A tug needs coordinates before arrival and must secure the pod before reporting success.',
      'Send a safe command sequence.',
      ['Report success', 'Send coordinates', 'Secure pod'],
      [1, 2, 0],
      'A report must follow confirmation.',
      'The tug receives a location, catches the pod, then confirms recovery.',
      'Remote recovery confirmed',
    ),
  ],
  'case': [
    CampaignScene(
      'memory',
      'The clerk has gone. A second witness remembers a long object wrapped in plain cloth. Revisit the visitor sketch if needed.',
      'Recall the pattern, then the shape of the container.',
      ['Striped', 'Round', 'Checked', 'Square'],
      [2, 1],
      'A checked garment stood beside a round container.',
      'The recorded details were a checked scarf and a round tin. The new account conflicts with the sketch.',
      'Second account disputed',
    ),
    CampaignScene(
      'edition-time',
      'A freight receipt carries a reliable stamp of 18:04. Both visitors set out at 18:00. The wall clock in the archive was still fast.',
      'Rebuild the sequence using the corrected wall clock.',
      ['Mira arrives', 'Sol arrives', 'Freight receipt', 'Edition moves'],
      [1, 3, 2, 0],
      'The two journeys took two and five minutes.',
      'Sol arrives at 18:02, the move occurs at 18:03, the receipt at 18:04 and Mira arrives at 18:05.',
      'Receipt follows the move',
    ),
  ],
  'witness': [
    CampaignScene(
      'counter-sign',
      'The lower copy matches the date, bundle count and editor’s countersignature. The witness still insists Mira gave the order at 18:03 in person.',
      'Which record disproves the timing of that claim?',
      ['Mira’s five-minute journey', 'A green tin', 'The scarf pattern'],
      [0],
      'Find a bound on her arrival.',
      'Mira could not arrive before 18:05. A signature establishes authorization independently of the witness.',
      'Witness timing rejected',
    ),
    CampaignScene(
      'report',
      'The editor confirms the signed correction order predates dispatch.',
      'Support a finding of authorized removal. Pick the independent document, then the corroborating testimony.',
      [
        'The scarf',
        'Signed dispatch register',
        'Editor confirmation',
        'Sol’s opportunity',
      ],
      [1, 2],
      'Opportunity is different from authority.',
      'The independent register and editor confirmation support an authorized move.',
      'Authorization independently confirmed',
    ),
  ],
  'bay': [
    CampaignScene(
      'crate-time',
      'The departing crate holds two bundles. The scale recorded 7 kg at 18:04 and the clock placed the move at 18:03.',
      'How long elapsed between the move and the weighing?',
      ['One minute', 'Two minutes', 'Five minutes'],
      [0],
      'The clock correction has already been applied.',
      'The readings are one minute apart. The crate could contain the edition.',
      'Loading window · one minute',
    ),
    CampaignScene(
      'custody',
      'Two corrected bundles return with a matching crate seal. No dispatch authorization is available.',
      'Support a limited report. Choose physical evidence first and the unresolved issue second.',
      [
        'Matching seal',
        'Confirmed theft',
        'Missing authorization',
        'Verified permission',
      ],
      [0, 2],
      'What can a seal establish?',
      'The seal supports continuity of custody. It cannot establish who approved the move.',
      'Custody traced · approval unknown',
    ),
  ],
};

extension CampaignBranches on CampaignPack {
  bool canResume(Json s) {
    final route = s['route'];
    if (route != null &&
        (route is! int || route < 0 || route >= routes.length)) {
      return false;
    }
    final entries = s['journal'];
    final seq = chapterList(route, s['expanded'] == true);
    if (entries is! List || entries.length > seq.length) {
      return false;
    }
    for (int i = 0; i < entries.length; i++) {
      final e = entries[i];
      if (e is! Json ||
          e['id'] != seq[i].id ||
          e['attempts'] is! int ||
          e['clue'] is! String ||
          e['source'] is! String ||
          e['reason'] is! String) {
        return false;
      }
    }
    final expected = seq.elementAtOrNull(entries.length);
    final answers = s['answers'] ?? [];
    return s['scene'] == (expected?.id ?? (route == null ? 'choice' : 'end')) &&
        answers is List &&
        answers.length <= (expected?.key.length ?? 0) &&
        answers.every(
          (n) => n is int && n >= 0 && n < (expected?.tiles.length ?? 0),
        ) &&
        answers.toSet().length == answers.length;
  }

  // Derived from the solved path. Replaying an earlier chapter rolls the
  // clocks and power budget back to exactly that point.
  Map<String, int> resources(Iterable<String> path) {
    final values = <String, int>{};
    if (id == 'gallery') {
      values['Stage seconds'] = 24;
    }
    if (id == 'orbit') {
      values.addAll({'Oxygen hours': 18, 'Power reserve': 20});
    }
    for (final step in path) {
      if (id == 'gallery') {
        final cost =
            const {
              'bridge': 6,
              'knots': 17,
              'repair-knot': 1,
              'arcade': 15,
              'square': 5,
              'silver': 4,
            }[step] ??
            0;
        values['Stage seconds'] = values['Stage seconds']! - cost;
      }
      if (id == 'orbit') {
        if (step == 'buffer') {
          values['Power reserve'] = 15;
        }
        if (step == 'flight-plan') {
          values['Power reserve'] = 20;
        }
        if (step == 'arm') {
          values['Oxygen hours'] = 12;
          values['Power reserve'] = 0;
        }
        if (step == 'third-seat') {
          values['Oxygen hours'] = 2;
        }
        if (step == 'array') {
          values['Commands'] = 3;
          values['Power reserve'] = 0;
        }
        if (step == 'tug') {
          values['Commands'] = 0;
        }
      }
    }
    return values;
  }

  List<CampaignScene> chapterList(int? route, bool expanded) => [
    ...scenes,
    if (expanded) ...?_extraCases[id],
    if (route != null) ...[
      routes[route],
      if (expanded) ...?_extraCases[routes[route].id],
    ],
  ];
  bool get fullGraph {
    final list = [
      ...chapterList(0, true),
      routes[1],
      ...?_extraCases[routes[1].id],
    ];
    return list.length == scenes.length + 8 &&
        list.map((s) => s.id).toSet().length == list.length &&
        list.every(
          (s) =>
              s.key.toSet().length == s.key.length &&
              s.key.isNotEmpty &&
              s.key.every((i) => i >= 0 && i < s.tiles.length) &&
              s.hint.isNotEmpty &&
              s.reason.isNotEmpty &&
              s.clue.isNotEmpty,
        );
  }

  int get bytes => utf8
      .encode(
        jsonEncode([
          id,
          name,
          genre,
          fork,
          ends,
          for (final s in [
            ...chapterList(0, true),
            routes[1],
            ...?_extraCases[routes[1].id],
          ])
            [s.id, s.story, s.task, s.tiles, s.key, s.hint, s.reason, s.clue],
        ]),
      )
      .length;
}

class _SignalMap extends CustomPainter {
  const _SignalMap(this.target, this.mark);
  final String target;
  final int mark;
  @override
  void paint(Canvas c, Size size) {
    final ink = Paint()
      ..color = const Color(0xff2d898a)
      ..strokeWidth = 2;
    final w = size.width / 5, h = size.height / 5;
    for (int i = 0; i <= 5; i++) {
      c.drawLine(Offset(w * i, 0), Offset(w * i, size.height), ink);
      c.drawLine(Offset(0, h * i), Offset(size.width, h * i), ink);
    }
    void dot(int x, int y, Color color) {
      c.drawCircle(
        Offset(w * (x + .5), h * (4.5 - y)),
        math.min(w, h) * .3,
        Paint()..color = color,
      );
    }

    dot(1, 1, const Color(0xff2d898a));
    if (target == 'delta-chart') {
      dot(3, 2, const Color(0xffc46c29));
    }
    if (mark >= 0) {
      dot(mark % 5, mark ~/ 5, const Color(0xffe93965));
    }
  }

  @override
  bool shouldRepaint(_SignalMap old) =>
      mark != old.mark || target != old.target;
}
