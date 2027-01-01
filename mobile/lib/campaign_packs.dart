part of 'hobbies.dart';

// Bundled with the signed application. No script, URL or arbitrary media
// loading. IDs stay stable across revisions, including optional story routes.
class CampaignScene {
  const CampaignScene(
    this.id,
    this.story,
    this.task,
    this.tiles,
    this.key,
    this.hint,
    this.reason,
    this.clue,
  );
  final String id, story, task, hint, reason, clue;
  final List<String> tiles;
  final List<int> key;
  bool solve(List<int> order) =>
      order.length == key.length &&
      order.indexed.every((e) => e.$2 == key[e.$1]);
}

class CampaignPack {
  const CampaignPack(
    this.id,
    this.name,
    this.genre,
    this.icon,
    this.color,
    this.scenes,
    this.fork,
    this.routes,
    this.ends,
  );
  final String id, name, genre, fork;
  final IconData icon;
  final Color color;
  final List<CampaignScene> scenes, routes;
  final List<String> ends;
  int get revision => 1;
  bool get valid {
    final keys = <String>{};
    return fullGraph &&
        scenes.length >= 3 &&
        routes.length == 2 &&
        ends.length == 2 &&
        ends.toSet().length == 2 &&
        [...scenes, ...routes].every(
          (s) =>
              keys.add(s.id) &&
              s.tiles.toSet().length == s.tiles.length &&
              s.key.isNotEmpty &&
              s.key.toSet().length == s.key.length &&
              s.key.every((i) => i >= 0 && i < s.tiles.length) &&
              s.hint.isNotEmpty &&
              s.reason.isNotEmpty,
        );
  }
}

const originalCampaigns = <CampaignPack>[
  CampaignPack(
    'radio',
    'The Last Transmission',
    'Radio mystery · Guided · 5 min',
    Icons.cell_tower,
    Color(0xff00767b),
    [
      CampaignScene(
        'blackout',
        'Operation Blackout\n“Keeper, the harbour lights have gone…” The voice cuts out. A call sign repeats in the dark.',
        'Read one group per letter. Tap two letters in order.\n— · —     /     · —',
        ['K', 'A', 'M'],
        [0, 1],
        'A starts with a dot. K begins and ends with a dash.',
        '— · — is K and · — is A. The silence divides letters.',
        'KA · Harbour network',
      ),
      CampaignScene(
        'chart',
        'A transfer schedule is pencilled beside the tide chart. The last pulse came at 21:12.',
        'Which antenna carried it? North pier left KA at 21:10. South pier joined KA at 21:11. The barge uses MK.',
        ['Barge', 'North pier', 'South pier'],
        [2],
        'Use both the channel and the time.',
        'North was disconnected two minutes earlier. Only South was on KA.',
        'KA was at South pier at 21:12.',
      ),
      CampaignScene(
        'contact-sheet',
        'Camera 7 survived the cut. Three stills show a courier leaving in a striped launch.',
        'Reconstruct the sequence from earliest to latest.',
        ['21:14 · launch', '21:09 · dock gate', '21:12 · radio light'],
        [1, 2, 0],
        'Compare the minutes on the frame stamps.',
        'The gate opens at 09, the light flashes at 12 and the launch leaves at 14.',
        'Camera 7 · striped launch at South until 21:14',
      ),
      CampaignScene(
        'alibi',
        'The courier says, “I was aboard the striped launch at North throughout the blackout.” The piers are a ten-minute crossing apart.',
        'Connect the location record first, then the piece of evidence that places the launch there.',
        ['Camera 7', 'Weather alert', 'KA schedule'],
        [2, 0],
        'One source locates the transmitter. Another shows the vessel.',
        'The schedule puts KA at South. The stills place the launch beside its light. Weather alone cannot locate it.',
        'The launch was at South. The North alibi fails.',
      ),
    ],
    'Warn the keeper or follow the launch?',
    [
      CampaignScene(
        'keeper',
        'Warn the keeper',
        'The keeper unlocks shelter for six people. Two more arrive. With three seats per launch, how many trips are needed?',
        ['2', '3', '4'],
        [1],
        'Round incomplete trips up.',
        'Eight people need two full loads and one pair.',
        'Shelter register recovered',
      ),
      CampaignScene(
        'wake',
        'Follow the launch',
        'A wake points east. Dock lights repeat every 4 minutes from 21:14. At what time is the third flash after departure?',
        ['21:22', '21:26', '21:30'],
        [1],
        'Departure is not the first flash.',
        'Add twelve minutes. A photograph at 21:26 identifies the relay.',
        'Relay serial recovered',
      ),
    ],
    [
      'Eight survivors watch the harbour come back to life. The courier slips away, but the shelter register names the person who ordered the cut.',
      'The launch leads you to a portable relay. Its serial proves the blackout was staged. The keeper sends a late all-clear from the crowded pier.',
    ],
  ),
  CampaignPack(
    'ruins',
    'Lost Civilization',
    'Spatial expedition · Intermediate · 6 min',
    Icons.temple_hindu,
    Color(0xffa45b29),
    [
      CampaignScene(
        'rose',
        'The river has shifted since the city was buried. A mosaic still marks the old compass.',
        'Turn a map a quarter turn clockwise. Which way does its north arrow point now?',
        ['West', 'South', 'East'],
        [2],
        'Imagine the hour hand moving from twelve to three.',
        'Three o’clock lies to the right. On a north-up chart that is east.',
        'The map is rotated east.',
      ),
      CampaignScene(
        'survey',
        'You face north at the well. Your compass is corrected. The shrine lies two squares east and one square north.',
        'Select the marked route. Coordinates run east then north. The well is (1,1).',
        ['(2,3)', '(3,2)', '(3,0)'],
        [1],
        'Add the east displacement first.',
        'Adding (2,1) to (1,1) places the shrine at (3,2).',
        'Shrine · (3,2)',
      ),
      CampaignScene(
        'mirror',
        'A floor inlay runs sun, moon, reed from west to east. Its other half is reflected across the eastern wall.',
        'Lay the reflected symbols from the wall outward.',
        ['Moon', 'Sun', 'Reed'],
        [2, 0, 1],
        'The closest stone stays closest.',
        'The wall touches the reed. Reflection reverses the order.',
        'The mirrored floor opens two passages.',
      ),
    ],
    'Take the high road or descend into the cistern?',
    [
      CampaignScene(
        'ridge',
        'Climb the ridge',
        'Two lookout posts on a straight ledge sit at 2 and 10 metres. Find the midpoint for the sighting lens.',
        ['4 m', '6 m', '8 m'],
        [1],
        'The midpoint is equally far from each post.',
        'Half the eight-metre gap is four. Add it to two.',
        'Observatory lens',
      ),
      CampaignScene(
        'well',
        'Descend into the cistern',
        'Every second tile is blue. Every third is carved. Count from tile one. Which is the first blue carving?',
        ['3', '4', '6'],
        [2],
        'Find the first common multiple.',
        'Six is divisible by both two and three.',
        'Flood gauge',
      ),
    ],
    [
      'The lens projects the lost city onto the dunes. You leave the vault sealed and publish a new map of its towers.',
      'A flood line on the cistern wall tells a quieter story. The city moved uphill by choice. Your team follows a stairway into daylight.',
    ],
  ),
  CampaignPack(
    'gallery',
    'The Perfect Heist',
    'Museum puzzle · Intermediate · 5 min',
    Icons.museum_outlined,
    Color(0xff724597),
    [
      CampaignScene(
        'invitation',
        'The curator invites you to a museum puzzle night. Replace a papier-mâché crown with a rose before the final bell.',
        'The frames read 2, 5, 11, 23. Double each number and add one. Choose the next frame.',
        ['46', '47', '48'],
        [1],
        'Double 23 before adding one.',
        '46 plus one gives 47. The frame opens.',
        'Frame 47 · painted key',
      ),
      CampaignScene(
        'curtain',
        'The toy theatre has three curtains. Blue opens before gold. Red opens after gold.',
        'Open all three in order.',
        ['Red', 'Blue', 'Gold'],
        [1, 2, 0],
        'Gold must have a neighbour on either side.',
        'Blue precedes gold and red follows it.',
        'Curtains unlocked',
      ),
      CampaignScene(
        'bells',
        'Two stage bells chime together at the start. One repeats every 6 seconds, the other every 8.',
        'When will both chime together again?',
        ['14 s', '24 s', '48 s'],
        [1],
        'Try multiples of eight.',
        '8 and 16 are not divisible by 6. The first match is 24.',
        '24 seconds remain until the bell.',
      ),
    ],
    'Rush straight across the painted bridge or take the clue-lined arcade?',
    [
      CampaignScene(
        'bridge',
        'Cross the bridge',
        'The bridge takes 6 seconds. You can spend 3 seconds per knot. How many knots fit in the remaining 24-second round?',
        ['6', '8', '9'],
        [0],
        'Subtract the crossing first.',
        '18 seconds divided by three gives six knots.',
        'A perfect six-knot rose',
      ),
      CampaignScene(
        'arcade',
        'Read the arcade clues',
        'The walk takes 15 seconds. A plaque reads “Choose the only square number.”',
        ['18', '25', '32'],
        [1],
        'Try multiplying five by itself.',
        'Five times five equals twenty-five.',
        'The curator’s silver rose',
      ),
    ],
    [
      'Six knots hold. The paper crown floats away on a stage balloon as your rose lands on the plinth just before the bell.',
      'The silver rose fits the false crown. A hidden music box opens and the curator bows beside you.',
    ],
  ),
  CampaignPack(
    'orbit',
    'Deep Space',
    'Resource management · Advanced · 7 min',
    Icons.rocket_launch_outlined,
    Color(0xff314f95),
    [
      CampaignScene(
        'orbit',
        'A distress flare crosses the bow of the survey ship Oriel. Your three oxygen banks show 18, 12 and 6 hours.',
        'At double the normal consumption, how long will the banks last?',
        ['36 h', '18 h', '9 h'],
        [1],
        'Add first, then account for the burn rate.',
        '36 hours at normal consumption means 18 at double.',
        'Oxygen · 18 hours',
      ),
      CampaignScene(
        'burn',
        'The rescue pod drifts beyond the debris field. Your ship accelerates at 2 metres per second squared from rest.',
        'What speed do you reach after 7 seconds?',
        ['9 m/s', '14 m/s', '49 m/s'],
        [1],
        'Multiply acceleration by time.',
        '2 times 7 gives 14 m/s. The 49 is a distance in metres.',
        'Intercept · 14 m/s',
      ),
      CampaignScene(
        'grid',
        'Power grid · 100 units. Life support needs 40, steering 25 and the heat shield 15.',
        'Set the largest safe allocation to the recovery arm.',
        ['15', '20', '25', '40'],
        [1],
        'Reserve the three critical loads.',
        'Critical loads total 80. Only 20 remain available.',
        '20 units spare · enough for one system',
      ),
    ],
    'Send the arm to the pod or power the long-range instruments?',
    [
      CampaignScene(
        'arm',
        'Rescue the crew',
        'The oxygen reserve of 18 hours now serves three people at equal rates instead of two. How long is left?',
        ['6 h', '12 h', '15 h'],
        [1],
        'Conserve person-hours.',
        '36 person-hours divided among three people gives twelve hours.',
        'Crew of three',
      ),
      CampaignScene(
        'array',
        'Restore instruments',
        'The return beam takes 8 seconds for a round trip at 300,000 km/s. How far away is the relay?',
        ['600,000 km', '1,200,000 km', '2,400,000 km'],
        [1],
        'Divide by two for a one-way journey.',
        'Four seconds times 300,000 gives 1,200,000 km.',
        'Relay coordinates',
      ),
    ],
    [
      'The pilot wakes as the arm retracts. With the array dark, you fly home by the stars and return with a third crew member.',
      'The array reaches a rescue tug. Its beacon catches the pod while Oriel returns alone with a chart of the debris field.',
    ],
  ),
  CampaignPack(
    'case',
    'The Investigator',
    'Deduction · Advanced · 6 min',
    Icons.fingerprint,
    Color(0xff855036),
    [
      CampaignScene(
        'ink',
        'The print room’s last edition disappeared. In the visitor sketch, a clerk wears a checked scarf and carries a round green tin.',
        'Which detail was checked?',
        ['Tin', 'Scarf', 'Coat'],
        [1],
        'Separate the pattern from the colour.',
        'The scarf was checked. The round tin was green.',
        'Checked scarf · round tin',
      ),
      CampaignScene(
        'clock',
        'A wall clock runs four minutes fast. It reads 18:07 when the edition is moved.',
        'What is the true time?',
        ['18:03', '18:07', '18:11'],
        [0],
        'The clock is ahead of the true time.',
        'Subtract four minutes from the display.',
        'Edition moved at 18:03',
      ),
      CampaignScene(
        'route',
        'At 18:00 Mira was at the press, five minutes away. Sol was two minutes away. Both left exactly at 18:00.',
        'Who could have reached the print room by 18:03?',
        ['Both', 'Sol', 'Mira'],
        [1],
        'Compare arrival times to the corrected clock.',
        'Mira arrives at 18:05. Sol could arrive at 18:02. Opportunity alone does not prove guilt.',
        'Only Sol could have arrived in time.',
      ),
    ],
    'Interview Sol or inspect the loading bay?',
    [
      CampaignScene(
        'witness',
        'Interview Sol',
        'Sol says the tin held a delivery order. Which source can independently verify authorization?',
        ['Scarf pattern', 'Clock display', 'Signed dispatch register'],
        [2],
        'Look for a document made by another person.',
        'The register identifies who approved the move. Neither a clock nor a scarf proves authority.',
        'Authorized dispatch',
      ),
      CampaignScene(
        'bay',
        'Inspect the bay',
        'At 18:02 an empty crate weighed 3 kg. It left at 18:04 weighing 7 kg. Each bundle weighs 2 kg. How many were added?',
        ['1', '2', '3'],
        [1],
        'Remove the weight of the empty crate.',
        'Four added kilograms account for two bundles.',
        'Two bundles dispatched',
      ),
    ],
    [
      'Sol produces a carbon copy. The editor authorized an emergency correction. Your report clears the clerk before the morning edition.',
      'The crate returns from the bindery with two corrected bundles. You file a chain of custody and leave the question of authorization open.',
    ],
  ),
];
