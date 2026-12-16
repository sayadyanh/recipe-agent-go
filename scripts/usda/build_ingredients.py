#!/usr/bin/env python3
"""Build internal/nutrition/data/ingredients.json from USDA FoodData Central.

Source: USDA FoodData Central, SR Legacy (April 2018), CSV download:
https://fdc.nal.usda.gov/fdc-datasets/FoodData_Central_sr_legacy_food_csv_2018-04.zip
USDA data is in the public domain (CC0).

Usage:
    python3 scripts/usda/build_ingredients.py <unzipped csv dir> > internal/nutrition/data/ingredients.json

Each ingredient names one SR Legacy food by fdc_id. Nutrients are copied per
100 g. Piece weights and volume weights come from that food's USDA portion
table (food_portion.csv) and are written here by hand, so every number in the
output can be traced back to a USDA row.
"""

import csv
import json
import sys

ML = {"cup": 236.588, "tbsp": 14.787, "tsp": 4.929, "fl oz": 29.574}

NUTRIENTS = {  # USDA nutrient id -> output field
    "1008": "kcal",
    "1003": "protein_g",
    "1004": "fat_g",
    "1005": "carbs_g",
    "1079": "fiber_g",
    "2000": "sugar_g",
    "1093": "sodium_mg",
}

# key: name, USDA fdc_id, "contains" flags (drive the diet rules), store aisle,
# piece = (label, grams) from a USDA portion, vol = (amount, unit, grams) from a
# USDA portion, aliases = other names the tools accept.
SPEC = {
    "chicken thigh": dict(name="Chicken thigh, boneless, skinless", fdc=173627, contains=["poultry"], aisle="Meat & seafood", piece=("chicken thigh", 149), aliases=["chicken thighs", "boneless chicken thigh"]),
    "chicken breast": dict(name="Chicken breast, boneless, skinless", fdc=171077, contains=["poultry"], aisle="Meat & seafood", piece=("chicken breast", 272), aliases=["chicken breasts", "boneless chicken breast"]),
    "flank steak": dict(name="Beef flank steak", fdc=169433, contains=["meat"], aisle="Meat & seafood", piece=("flank steak", 202), aliases=["beef flank steak"]),
    "ground beef": dict(name="Ground beef, 85% lean", fdc=171796, contains=["meat"], aisle="Meat & seafood", aliases=["minced beef", "beef mince"]),
    "salmon": dict(name="Salmon fillet", fdc=175167, contains=["fish"], aisle="Meat & seafood", aliases=["salmon fillet", "salmon fillets"]),
    "shrimp": dict(name="Shrimp, peeled", fdc=175179, contains=["shellfish"], aisle="Meat & seafood", aliases=["prawns", "prawn"]),
    "firm tofu": dict(name="Firm tofu", fdc=172475, contains=["soy"], aisle="Refrigerated", vol=(0.5, "cup", 126), aliases=["tofu", "extra firm tofu"]),
    "egg": dict(name="Egg", fdc=171287, contains=["egg"], aisle="Dairy & eggs", piece=("large egg", 50), aliases=["eggs", "large egg", "large eggs"]),
    "butter": dict(name="Butter", fdc=173410, contains=["dairy"], aisle="Dairy & eggs", vol=(1, "cup", 227), aliases=["salted butter", "unsalted butter"]),
    "milk": dict(name="Whole milk", fdc=171265, contains=["dairy"], aisle="Dairy & eggs", vol=(1, "cup", 244), aliases=["whole milk"]),
    "greek yogurt": dict(name="Greek yogurt, plain", fdc=171304, contains=["dairy"], aisle="Dairy & eggs", aliases=["yogurt", "plain yogurt"]),
    "feta": dict(name="Feta cheese", fdc=173420, contains=["dairy"], aisle="Dairy & eggs", vol=(1, "cup", 150), aliases=["feta cheese"]),
    "parmesan": dict(name="Parmesan, grated", fdc=171247, contains=["dairy"], aisle="Dairy & eggs", vol=(1, "cup", 100), aliases=["parmesan cheese", "parmigiano", "parmigiano reggiano"]),
    "cheddar": dict(name="Cheddar cheese", fdc=170899, contains=["dairy"], aisle="Dairy & eggs", aliases=["cheddar cheese", "shredded cheddar"]),
    "chickpeas": dict(name="Chickpeas, canned, drained", fdc=173800, contains=[], aisle="Canned goods", aliases=["garbanzo beans", "chickpea"]),
    "black beans": dict(name="Black beans, canned", fdc=175188, contains=[], aisle="Canned goods", vol=(1, "cup", 240), aliases=["black bean"]),
    "kidney beans": dict(name="Kidney beans, canned, drained", fdc=174285, contains=[], aisle="Canned goods", aliases=["red kidney beans", "kidney bean"]),
    "red lentils": dict(name="Red lentils, dry", fdc=174284, contains=[], aisle="Pantry", vol=(1, "cup", 192), aliases=["lentils", "red lentil"]),
    "spaghetti": dict(name="Spaghetti, dry", fdc=169736, contains=["gluten"], aisle="Pantry", aliases=["pasta", "dry pasta", "linguine"]),
    "egg noodles": dict(name="Egg noodles, dry", fdc=169731, contains=["gluten", "egg"], aisle="Pantry", aliases=["egg noodle"]),
    "white rice": dict(name="White rice, long-grain, dry", fdc=168877, contains=[], aisle="Pantry", vol=(1, "cup", 185), aliases=["rice", "long grain rice", "jasmine rice"]),
    "cooked rice": dict(name="White rice, cooked", fdc=168878, contains=[], aisle="Pantry", vol=(1, "cup", 158), aliases=["cooked white rice", "leftover rice"]),
    "arborio rice": dict(name="Arborio rice, dry", fdc=168879, contains=[], aisle="Pantry", vol=(1, "cup", 195), aliases=["risotto rice"]),
    "rice noodles": dict(name="Rice noodles, dry", fdc=169742, contains=[], aisle="Pantry", aliases=["rice noodle", "rice stick noodles"]),
    "quinoa": dict(name="Quinoa, dry", fdc=168874, contains=[], aisle="Pantry", vol=(1, "cup", 170), aliases=[]),
    "rolled oats": dict(name="Rolled oats", fdc=173904, contains=["gluten"], aisle="Pantry", vol=(1, "cup", 81), aliases=["oats", "oatmeal", "old fashioned oats"]),
    "flour": dict(name="All-purpose flour", fdc=168894, contains=["gluten"], aisle="Baking", vol=(1, "cup", 125), aliases=["all-purpose flour", "plain flour", "wheat flour"]),
    "corn tortilla": dict(name="Corn tortilla", fdc=175036, contains=[], aisle="Bakery", piece=("corn tortilla", 24), aliases=["corn tortillas", "tortilla", "tortillas"]),
    "croutons": dict(name="Croutons", fdc=172751, contains=["gluten"], aisle="Bakery", vol=(1, "cup", 30), aliases=["crouton"]),
    "onion": dict(name="Onion", fdc=170000, contains=[], aisle="Produce", piece=("medium onion", 110), vol=(1, "cup", 160), aliases=["yellow onion", "white onion", "onions"]),
    "red onion": dict(name="Red onion", fdc=170000, contains=[], aisle="Produce", piece=("medium red onion", 110), vol=(1, "cup", 160), aliases=["red onions"]),
    "garlic": dict(name="Garlic", fdc=169230, contains=[], aisle="Produce", piece=("clove", 3), vol=(1, "tsp", 2.8), aliases=["garlic clove", "garlic cloves", "cloves garlic"]),
    "ginger": dict(name="Fresh ginger", fdc=169231, contains=[], aisle="Produce", vol=(1, "tsp", 2), aliases=["fresh ginger", "ginger root"]),
    "carrot": dict(name="Carrot", fdc=170393, contains=[], aisle="Produce", piece=("medium carrot", 61), vol=(1, "cup", 128), aliases=["carrots"]),
    "celery": dict(name="Celery", fdc=169988, contains=[], aisle="Produce", piece=("stalk", 40), vol=(1, "cup", 101), aliases=["celery stalk", "celery stalks"]),
    "broccoli": dict(name="Broccoli", fdc=170379, contains=[], aisle="Produce", vol=(1, "cup", 91), aliases=["broccoli florets"]),
    "spinach": dict(name="Spinach", fdc=168462, contains=[], aisle="Produce", vol=(1, "cup", 30), aliases=["baby spinach"]),
    "asparagus": dict(name="Asparagus", fdc=168389, contains=[], aisle="Produce", piece=("spear", 16), aliases=["asparagus spears"]),
    "red bell pepper": dict(name="Red bell pepper", fdc=170108, contains=[], aisle="Produce", piece=("red bell pepper", 119), vol=(1, "cup", 149), aliases=["bell pepper", "red pepper", "bell peppers"]),
    "tomato": dict(name="Tomato", fdc=170457, contains=[], aisle="Produce", piece=("medium tomato", 123), vol=(1, "cup", 180), aliases=["tomatoes", "fresh tomato"]),
    "cherry tomatoes": dict(name="Cherry tomatoes", fdc=170457, contains=[], aisle="Produce", piece=("cherry tomato", 17), vol=(1, "cup", 149), aliases=["cherry tomato", "grape tomatoes"]),
    "canned tomatoes": dict(name="Canned diced tomatoes", fdc=170051, contains=[], aisle="Canned goods", vol=(1, "cup", 240), aliases=["diced tomatoes", "canned diced tomatoes"]),
    "crushed tomatoes": dict(name="Crushed tomatoes, canned", fdc=170501, contains=[], aisle="Canned goods", vol=(0.5, "cup", 121), aliases=["tomato puree", "passata"]),
    "tomato paste": dict(name="Tomato paste", fdc=170459, contains=[], aisle="Canned goods", vol=(1, "tbsp", 16), aliases=[]),
    "cucumber": dict(name="Cucumber", fdc=168409, contains=[], aisle="Produce", piece=("cucumber", 301), aliases=["cucumbers"]),
    "mushrooms": dict(name="White mushrooms", fdc=169251, contains=[], aisle="Produce", piece=("medium mushroom", 18), vol=(1, "cup", 70), aliases=["mushroom", "button mushrooms", "cremini mushrooms"]),
    "romaine": dict(name="Romaine lettuce", fdc=169247, contains=[], aisle="Produce", vol=(1, "cup", 47), aliases=["romaine lettuce", "lettuce"]),
    "green onion": dict(name="Green onion", fdc=170005, contains=[], aisle="Produce", piece=("green onion", 15), aliases=["green onions", "scallion", "scallions", "spring onion"]),
    "avocado": dict(name="Avocado", fdc=171705, contains=[], aisle="Produce", piece=("avocado", 201), aliases=["avocados"]),
    "jalapeño": dict(name="Jalapeño", fdc=168576, contains=[], aisle="Produce", piece=("jalapeño", 14), aliases=["jalapeno", "jalapenos", "jalapeños"]),
    "peas and carrots": dict(name="Peas and carrots, frozen", fdc=170425, contains=[], aisle="Frozen", vol=(0.5, "cup", 70), aliases=["frozen peas and carrots"]),
    "cilantro": dict(name="Cilantro", fdc=169997, contains=[], aisle="Produce", vol=(0.25, "cup", 4), aliases=["fresh cilantro", "coriander leaves"]),
    "parsley": dict(name="Parsley", fdc=170416, contains=[], aisle="Produce", vol=(1, "cup", 60), aliases=["fresh parsley"]),
    "basil": dict(name="Basil", fdc=172232, contains=[], aisle="Produce", vol=(0.25, "cup", 6), aliases=["fresh basil", "basil leaves"]),
    "olives": dict(name="Black olives", fdc=169094, contains=[], aisle="Canned goods", vol=(1, "tbsp", 8.4), aliases=["black olives", "kalamata olives", "olive"]),
    "lemon": dict(name="Lemon", fdc=167746, contains=[], aisle="Produce", piece=("lemon", 84), aliases=["lemons"]),
    "lemon juice": dict(name="Lemon juice", fdc=167747, contains=[], aisle="Produce", vol=(1, "cup", 244), aliases=[]),
    "lime": dict(name="Lime", fdc=168155, contains=[], aisle="Produce", piece=("lime", 67), aliases=["limes"]),
    "lime juice": dict(name="Lime juice", fdc=168156, contains=[], aisle="Produce", vol=(1, "cup", 242), aliases=[]),
    "orange juice": dict(name="Orange juice", fdc=169098, contains=[], aisle="Refrigerated", vol=(1, "cup", 248), aliases=["fresh orange juice"]),
    "banana": dict(name="Banana", fdc=173944, contains=[], aisle="Produce", piece=("medium banana", 118), aliases=["bananas"]),
    "blueberries": dict(name="Blueberries", fdc=171711, contains=[], aisle="Produce", vol=(1, "cup", 148), aliases=["blueberry"]),
    "apple": dict(name="Apple", fdc=171688, contains=[], aisle="Produce", piece=("medium apple", 182), aliases=["apples"]),
    "olive oil": dict(name="Olive oil", fdc=171413, contains=[], aisle="Pantry", vol=(1, "cup", 216), aliases=["extra virgin olive oil", "evoo"]),
    "vegetable oil": dict(name="Vegetable oil (canola)", fdc=172336, contains=[], aisle="Pantry", vol=(1, "cup", 218), aliases=["canola oil", "neutral oil", "oil"]),
    "sesame oil": dict(name="Sesame oil", fdc=171016, contains=["sesame"], aisle="Pantry", vol=(1, "cup", 218), aliases=["toasted sesame oil"]),
    "soy sauce": dict(name="Soy sauce", fdc=174277, contains=["gluten", "soy"], aisle="Pantry", vol=(1, "cup", 255), aliases=["shoyu"]),
    "tamari": dict(name="Tamari (gluten-free soy sauce)", fdc=174278, contains=["soy"], aisle="Pantry", vol=(1, "tbsp", 18), aliases=["gluten-free soy sauce"]),
    "honey": dict(name="Honey", fdc=169640, contains=["honey"], aisle="Pantry", vol=(1, "cup", 339), aliases=[]),
    "sugar": dict(name="Granulated sugar", fdc=169655, contains=[], aisle="Baking", vol=(1, "cup", 200), aliases=["granulated sugar", "white sugar"]),
    "brown sugar": dict(name="Brown sugar", fdc=168833, contains=[], aisle="Baking", vol=(1, "cup", 220), aliases=["light brown sugar", "dark brown sugar"]),
    "cornstarch": dict(name="Cornstarch", fdc=169698, contains=[], aisle="Baking", vol=(1, "cup", 128), aliases=["corn starch", "cornflour"]),
    "cider vinegar": dict(name="Apple cider vinegar", fdc=173469, contains=[], aisle="Pantry", vol=(1, "cup", 239), aliases=["apple cider vinegar", "vinegar"]),
    "red wine vinegar": dict(name="Red wine vinegar", fdc=172240, contains=[], aisle="Pantry", vol=(1, "cup", 239), aliases=[]),
    "coconut milk": dict(name="Coconut milk, canned", fdc=170173, contains=[], aisle="Canned goods", vol=(1, "cup", 226), aliases=["canned coconut milk"]),
    "chicken broth": dict(name="Chicken broth", fdc=174536, contains=["poultry"], aisle="Canned goods", vol=(1, "cup", 249), aliases=["chicken stock"]),
    "vegetable broth": dict(name="Vegetable broth", fdc=171583, contains=[], aisle="Canned goods", vol=(1, "cup", 221), aliases=["vegetable stock"]),
    "peanut butter": dict(name="Peanut butter, smooth", fdc=174266, contains=["peanut"], aisle="Pantry", vol=(1, "cup", 258), aliases=["smooth peanut butter"]),
    "peanuts": dict(name="Roasted peanuts", fdc=174262, contains=["peanut"], aisle="Pantry", aliases=["roasted peanuts", "peanut"]),
    "tahini": dict(name="Tahini", fdc=170189, contains=["sesame"], aisle="Pantry", vol=(1, "tbsp", 15), aliases=["sesame paste"]),
    "chia seeds": dict(name="Chia seeds", fdc=170554, contains=[], aisle="Pantry", aliases=["chia"]),
    "baking powder": dict(name="Baking powder", fdc=172803, contains=[], aisle="Baking", vol=(1, "tsp", 4.6), aliases=[]),
    "baking soda": dict(name="Baking soda", fdc=175040, contains=[], aisle="Baking", vol=(1, "tsp", 4.6), aliases=["bicarbonate of soda"]),
    "vanilla extract": dict(name="Vanilla extract", fdc=173471, contains=[], aisle="Baking", vol=(1, "cup", 208), aliases=["vanilla"]),
    "chocolate chips": dict(name="Semisweet chocolate chips", fdc=167976, contains=["dairy"], aisle="Baking", vol=(1, "cup", 168), aliases=["semisweet chocolate chips"]),
    "salt": dict(name="Salt", fdc=173468, contains=[], aisle="Spices", vol=(1, "cup", 292), aliases=["kosher salt", "sea salt", "table salt"]),
    "black pepper": dict(name="Black pepper", fdc=170931, contains=[], aisle="Spices", vol=(1, "tsp", 2.3), aliases=["pepper", "ground black pepper"]),
    "cumin": dict(name="Ground cumin", fdc=170923, contains=[], aisle="Spices", vol=(1, "tsp", 2.1), aliases=["ground cumin", "cumin seeds"]),
    "paprika": dict(name="Paprika", fdc=171329, contains=[], aisle="Spices", vol=(1, "tsp", 2.3), aliases=["smoked paprika", "sweet paprika"]),
    "chili powder": dict(name="Chili powder", fdc=171319, contains=[], aisle="Spices", vol=(1, "tsp", 2.7), aliases=[]),
    "curry powder": dict(name="Curry powder", fdc=170924, contains=[], aisle="Spices", vol=(1, "tsp", 2), aliases=[]),
    "oregano": dict(name="Dried oregano", fdc=171328, contains=[], aisle="Spices", vol=(1, "tsp", 1), aliases=["dried oregano"]),
    "thyme": dict(name="Dried thyme", fdc=170938, contains=[], aisle="Spices", vol=(1, "tsp", 1), aliases=["dried thyme"]),
    "cinnamon": dict(name="Ground cinnamon", fdc=171320, contains=[], aisle="Spices", vol=(1, "tsp", 2.6), aliases=["ground cinnamon"]),
    "red pepper flakes": dict(name="Red pepper flakes", fdc=170932, contains=[], aisle="Spices", vol=(1, "tsp", 1.8), aliases=["chili flakes", "crushed red pepper", "cayenne"]),
    "caesar dressing": dict(name="Caesar dressing", fdc=169055, contains=["egg", "dairy", "fish"], aisle="Pantry", aliases=[]),
}


def main(csv_dir):
    wanted = {str(v["fdc"]) for v in SPEC.values()}
    desc = {}
    with open(f"{csv_dir}/food.csv", newline="") as f:
        for row in csv.DictReader(f):
            if row["fdc_id"] in wanted:
                desc[row["fdc_id"]] = row["description"]
    per100 = {}
    with open(f"{csv_dir}/food_nutrient.csv", newline="") as f:
        for row in csv.DictReader(f):
            if row["fdc_id"] in wanted and row["nutrient_id"] in NUTRIENTS:
                per100.setdefault(row["fdc_id"], {})[NUTRIENTS[row["nutrient_id"]]] = float(row["amount"])

    out = []
    for key, s in sorted(SPEC.items()):
        fid = str(s["fdc"])
        if fid not in desc:
            sys.exit(f"{key}: fdc_id {fid} not in food.csv")
        n = per100.get(fid, {})
        if "kcal" not in n:
            sys.exit(f"{key}: no energy value for fdc_id {fid}")
        item = {
            "key": key,
            "name": s["name"],
            "aliases": s["aliases"],
            "contains": s["contains"],
            "aisle": s["aisle"],
            "usda": {"fdc_id": s["fdc"], "description": desc[fid]},
            "per_100g": {field: round(n.get(field, 0.0), 2) for field in NUTRIENTS.values()},
        }
        if "piece" in s:
            item["piece"] = {"label": s["piece"][0], "grams": s["piece"][1]}
        if "vol" in s:
            amount, unit, grams = s["vol"]
            item["grams_per_ml"] = round(grams / (amount * ML[unit]), 4)
        out.append(item)
    json.dump({"source": "USDA FoodData Central, SR Legacy (April 2018), public domain", "ingredients": out},
              sys.stdout, ensure_ascii=False, indent=1)
    sys.stdout.write("\n")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    main(sys.argv[1])
