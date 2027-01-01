"""Build the LifeOS catalog extension. Run with Python 3, pass a local en.json.

Input: https://laurentwu.github.io/open-exercises-dataset/data/en.json
Open Exercises Dataset by Laurent Wu, CC BY 4.0
https://github.com/laurentwu/open-exercises-dataset
https://creativecommons.org/licenses/by/4.0/
This import normalizes names, muscles and equipment for LifeOS, merges aliases,
and assigns conservative local difficulty labels. The existing Free Exercise DB
remains authoritative for saved IDs. No image binaries are distributed here.
"""
import collections
import hashlib
import json
import re
import sys
from pathlib import Path

assets = Path(__file__).resolve().parents[1] / "assets" / "daily"
legacy = json.loads((assets / "exercises.json").read_text(encoding="utf-8"))
raw = Path(sys.argv[1]).read_bytes()
data = json.loads(raw)
if data["version"] != "0.2.0":
    raise ValueError("Review new source, license and media revision before updating")
equipment = {
    "resistance-band": "bands", "cable-machine": "cable", "kettlebell": "kettlebells",
    "stability-ball": "exercise ball", "foam-roller": "foam roll", "ez-bar": "e-z curl bar",
}
muscles = {
    "abs": "abdominals", "quads": "quadriceps", "upper-back": "middle back",
    "rear-delts": "shoulders", "side-delts": "shoulders", "front-delts": "shoulders",
}


def normalize(name):
    name = re.sub(r"[^a-z0-9]+", " ", name.lower()).strip()
    for a, b in [
        ("push up", "pushup"), ("pull up", "pullup"), ("chin up", "chinup"),
        ("single arm", "one arm"), ("single leg", "one leg"), ("pull down", "pulldown"),
        ("bodyweight ", ""), ("dumbbells", "dumbbell"), ("ez bar", "ez"),
        ("e z", "ez"), ("biceps", "bicep"), ("triceps", "tricep"),
        ("one arm", "1 arm"), ("one leg", "1 leg"), ("flyes", "fly"),
        ("flies", "fly"), ("bent over", "bentover"), ("push down", "pushdown"),
        ("barbell bench press medium grip", "barbell bench press"),
    ]:
        name = name.replace(a, b)
    return " ".join(sorted(re.sub(r"(?<!s)s\b", "", name).split()))


def convert(values, table):
    return list(dict.fromkeys(table.get(x, x.replace("-", " ")) for x in values))


def tempo(name):
    # Different training protocols use the same movement and base illustration.
    # Never apply these modes to ballistic or already modified repetitions.
    name = name.lower()
    if re.search(r"neck|wrist|sled|rocking|towel|throw|snatch|jerk|power |clean |jump|push press|ballistic|pause|partial|negative|split jerk|isometric|explosive|plyo|hold|behind.the.neck|cheat|swing|sprint|rotation|pistol|band.assisted|assisted|handstand|to press|burpee|muscle.up|push.away|spoto|clap|pin press", name):
        return
    for pattern, phase in [
        (r"\brow[s]?$|pull.downs?$|pulldowns?$|face pulls?$|reverse fl(y|yes)$", "pull"),
        (r"curls?$|extensions?$|extensions? (with|on) |pushdowns?$|kickbacks?$", "flex"),
        (r"calf raises?$|lateral raises?$|glute bridges?$|hip thrusts?$|front raises?$", "raise"),
        (r"bench press$|chest press$|shoulder press$|push.?ups?$|floor press$|leg press$", "press"),
        (r"squats?$|lunges?$", "squat"),
    ]:
        if re.search(pattern, name):
            return phase


def main():
    seen = {}
    patches = collections.defaultdict(dict)
    patches["Iron_Cross"]["instructions"] = [
        "Start in a comfortable squat with light dumbbells together in front of you.",
        "Stand up while opening your arms out to each side at shoulder level.",
        "Bring your hands together again as you lower into the next squat.",
    ]
    patches["Side_Jackknife"]["instructions"] = [
        "Lie on your side with legs extended and your upper hand resting near your ear.",
        "Raise your upper leg and curl your ribs toward that hip without pulling on your neck.",
        "Lower gently and repeat, then change sides.",
    ]
    new = []
    for entry in legacy:
        key = normalize(entry["name"])
        if key in seen:
            patches[entry["id"]]["duplicateOf"] = seen[key]["id"]
        else:
            seen[key] = entry
    for e in data["exercises"]:
        if e.get("deprecated"):
            continue
        names = [e["name"], *e["aliases"]]
        existing = next((seen[normalize(n)] for n in names if normalize(n) in seen), None)
        gear = convert(e["equipment"], equipment)
        # Ambiguous short aliases can represent different apparatus.
        if existing and existing["equipment"] in {
            "dumbbell", "barbell", "machine", "cable", "bands", "kettlebells",
        } and existing["equipment"] not in gear and existing["name"].lower() != e["name"].lower():
            existing = None
        path = e["media"]["webp"]
        if not re.fullmatch(r"media/[a-z0-9-]+\.webp", path):
            raise ValueError(path)
        if existing:
            target = existing
        else:
            target = {
                "id": "oed/" + e["id"], "name": e["name"],
                "mechanic": e.get("mechanic"), "equipment": gear[0] if gear else "body only",
                "requires": gear, "category": e["category"], "metrics": e["metrics"],
                "primaryMuscles": convert(e["muscles"]["primary"], muscles),
                "secondaryMuscles": convert(e["muscles"]["secondary"], muscles),
                "instructions": e["steps"], "images": [], "laterality": e["laterality"],
                "level": "expert" if re.search(r"muscle-up|handstand|pistol|snatch|jerk|planche|behind-the-neck|nordic|dragon.flag|clapping", e["id"]) else "intermediate",
            }
            new.append(target)
        patch = patches[target["id"]]
        patch.setdefault("webp", path)
        patch.setdefault("tips", e["tips"])
        patch["aliases"] = sorted(set(patch.get("aliases", []) + names) - {target["name"]})
        for name in names:
            seen[normalize(name)] = target

    for e in legacy + new:
        phase = tempo(e["name"])
        if (phase and e["category"] == "strength" and e["level"] != "expert"
                and "reps" in e.get("metrics", ["reps"])
                and (e["images"] or patches[e["id"]].get("webp"))):
            patches[e["id"]]["tempo"] = phase
    for e in new:
        e.update(patches.pop(e["id"]))
    result = {"version": data["version"], "sourceHash": hashlib.sha256(raw).hexdigest(),
              "patches": dict(patches), "new": new}
    (assets / "gym_catalog.json").write_text(json.dumps(result, ensure_ascii=False,
        separators=(",", ":")) + "\n", encoding="utf-8")
    unique = [e for e in legacy if not patches.get(e["id"], {}).get("duplicateOf")] + new
    variants = sum(bool(patches.get(e["id"], e).get("tempo")) for e in unique)
    print(len(unique), "base movements and", variants, "paced variations")


if __name__ == "__main__":
    main()
