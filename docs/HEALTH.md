# Health

Each member has a private log. Household controls govern access, and members can set a separate Health PIN. A successful initial connection and unlock is required. Offline edits made while the log is open are queued in encrypted browser storage or Android secure storage. Keep the device data until pending changes sync. JSON exports contain readable personal data.

## Activity

In Daily → Body, choose **Review steps** for a one-time Health Connect import. Review the total before confirming the save. For automatic updates choose **Automatic steps** and select one source. The phone counter works in the background from the time you enable it. Health Connect supplies a combined total for each day.

Today, Body and Insights can sync changed totals to your private server when the app is in the foreground with Body access. The phone sensor reports up to seven days. Health Connect checks today and yesterday. A locked Body, pending edits or missing permission prevent the automatic import. Turning automatic steps off stops automatic imports. Existing server records remain in the log until you delete them. Disable the corresponding source before deleting a day that would otherwise be imported again.

- [Health Connect setup and permissions](https://developer.android.com/health-and-fitness/health-connect/get-started)
- [Step counts](https://developer.android.com/health-and-fitness/health-connect/features/steps) and [aggregation](https://developer.android.com/health-and-fitness/health-connect/aggregate-data)

An import repeats the same record identifier for the date and zone. A full-day manual override takes precedence. Otherwise an interval replaces its overlapping share of the daily aggregate, and adjustments add or subtract steps. Partial overlaps assume an even rate during each interval. The newest reading wins ties. Days are displayed in the viewing zone, with original source and zone retained. An empty chart point means the value is missing.

## Meal estimates

Search, review and edit amounts before saving. Energy and macros scale with ingredient grams and servings. Egyptian recipes are editable estimates. A barcode retrieves a dish you saved with that code. There is no external product lookup. An optional photo is processed on the private server. Tesseract can read visible Arabic and English text when the language packs are installed. A coarse colour comparison can suggest similar saved meals. Neither method can reliably identify the dish or weigh portions. The server discards the image. Removing the photo before saving also discards the colour signature.

The packaged catalogue includes 7,793 records with complete energy, protein, fat and carbohydrate values from USDA Agricultural Research Service, [FoodData Central, SR Legacy, April 2018](https://fdc.nal.usda.gov/download-datasets/). The nutrition values are per 100 g. The suggested portion is a starting point.

To regenerate, extract [the CSV archive](https://fdc.nal.usda.gov/fdc-datasets/FoodData_Central_sr_legacy_food_csv_2018-04.zip) and run `node backend/internal/foods/build.mjs <directory>` with the directory containing food.csv, food_nutrient.csv and food_portion.csv. An optional second argument supplies the filename prefix. The source archive SHA-256 is `b80817294b8850530aaedf2e515c02593b1824f763a0ff356e5c2081643e6fd0`.
