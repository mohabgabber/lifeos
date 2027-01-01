"""Create a separate, reproducible subset of Open Food Facts, ODbL 1.0.
Never query for user-entered terms. Run from the repository root for maintenance.
"""
import gzip, json, math, pathlib, re, time, urllib.request, urllib.parse
out = pathlib.Path("backend/internal/foods/products.json.gz")
source = "https://world.openfoodfacts.org/api/v2/search?"
fields = "code,brands,product_name,product_name_ar,product_name_en,quantity,nutriments,nutrition_data_per,product_quantity_unit,ingredients_text,allergens_tags,traces_tags"
def product(row, market):
    code = str(row.get("code",""))
    if not re.fullmatch(r"\d{8,14}", code): return
    names = list(dict.fromkeys(str(row.get(k) or "").strip() for k in ("product_name_en","product_name","product_name_ar") if row.get(k)))
    if not names: return
    brand = str(row.get("brands") or "").split(",")[0].strip()
    name = names[0] if names[0].casefold().startswith(brand.casefold()) else (brand+" "+names[0]).strip()
    if len(name.encode())>230: return
    m = re.fullmatch(r"\s*(\d+(?:[.,]\d+)?)\s*(g|ml|kg|l|cl)\s*",str(row.get("quantity","")).lower())
    if not m: return
    unit = m[2]
    amount = float(m[1].replace(",","."))*{"kg":1000,"l":1000,"cl":10}.get(unit,1)
    liquid = unit in {"l","cl","ml"}
    if not 0<amount<=20000: return
    try:
        kcal,protein,fat,carbs = [float(row["nutriments"][k+"_100g"]) for k in ("energy-kcal","proteins","fat","carbohydrates")]
    except (ValueError,TypeError,KeyError): return
    if not all(math.isfinite(x) and 0<=x<=100 for x in (protein,fat,carbs)) or not 0<=kcal<=950 or protein+fat+carbs>105: return
    if abs(kcal-(4*(protein+carbs)+9*fat))>max(25,kcal*.35):return
    label=str(row.get("ingredients_text") or "").strip()
    if len(brand.encode())>180 or len(label.encode())>2500: label=""
    tags=", ".join(tag for key in ("allergens_tags","traces_tags") for tag in (row.get(key) or []) if isinstance(tag,str))
    if len(tags.encode())>800: tags=""; label=""
    return dict(id="off-"+code,name=name,brand=brand if len(brand.encode())<=180 else "",market=market,net=amount,variant=names[0],ingredientsText=label,allergens=tags,portion=f"{amount:g} {'ml' if liquid else 'g'} · {market}",source="Open Food Facts · ODbL · "+code,grams=0 if liquid else amount,ml=amount if liquid else 0,protein=protein,kcal=kcal,fat=fat,carbs=carbs,aliases=" ".join(names)[:270])
def main():
    products={p["id"]:p for p in json.loads(gzip.decompress(out.read_bytes()))} if out.exists() else {}
    throttled=False
    for key,market,pages in [('countries_tags','Egypt',20),('brands_tags_en','Monster Energy',4),('brands_tags_en','Doritos',4),('brands_tags_en','Pepsi',4),('countries_tags','Saudi Arabia',6),('countries_tags','United Arab Emirates',6),('countries_tags','Kuwait',3),('brands_tags_en','Chipsy',2),('brands_tags_en','Danone',3)]:
        if throttled: break
        errors=0
        for page in range(1,pages+1):
            value='en:'+market.lower().replace(' ','-') if key=='countries_tags' else market
            url=source+urllib.parse.urlencode({key:value,'fields':fields,'page_size':50,'page':page,'sort_by':'unique_scans_n'})
            req=urllib.request.Request(url,headers={"User-Agent":"LifeOS/2.8.0"})
            try:
                with urllib.request.urlopen(req,timeout=24) as response:
                    raw=json.loads(response.read(12_000_000))
                for row in raw["products"]:
                    item=product(row,market if key.startswith("countries") else "International")
                    if item and (market=="Egypt" or products.get(item["id"],{}).get("market")!="Egypt"): products[item["id"]]=item
                print(market,page,len(products),flush=True)
                if len(raw["products"])<50:break
            except Exception as exc:
                print(market,page,exc,flush=True)
                errors+=1
                if getattr(exc,'code',0)==429:
                    throttled=True
                    break
                if errors>=2:break
            finally:time.sleep(7)
    if len(products)<50: raise ValueError("Too few complete labels, keeping prior snapshot")
    if out.exists() and len(json.loads(gzip.decompress(out.read_bytes())))*.8>len(products): raise ValueError("Incomplete refresh")
    temp=out.with_suffix(".part")
    temp.write_bytes(gzip.compress(json.dumps(list(products.values()),ensure_ascii=False).encode(),mtime=0))
    temp.replace(out)
if __name__=="__main__": main()
