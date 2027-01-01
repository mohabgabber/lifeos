# Atlas

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](index.html) and [upgrade guide](upgrade.md). The web portal handles sign-in and downloads only.

On the web and Android, open Atlas from the app library. The region map starts near the Mediterranean at 100 CE. Search historical and modern names, pan or zoom, select a place, step through a journey or save a view. Comparison links two views to the same camera. Android keeps the timeline above the app dock. Drag up the information panel for chronology, citations and related places.

## Dates and coverage

The 15 snapshots cover 3000 BCE to 2000 CE. A selected year uses the nearest available boundary snapshot and shows that date separately. Ties favor the earlier map. The time slider uses a continuous internal index with 1 BCE at index 0 and 1 CE at index 1. There is no historical year zero. Place names and events follow the selected date. Dates marked “c.” are estimates. Borders are approximate, sometimes overlapping. An empty area means the source lacks a mapped territory. Modern coastlines are a reference, and gold exchange links and blue movement links are schematic.

Guide 1.2 contains 26 places, 60 chronology entries, eight journeys and five schematic links. The Sahel, Maghreb, Swahili coast and Great Zimbabwe join the earlier coverage. Each new event names a source listed in its place entry. Search includes event text. A highlighted link connects documented places. It gives neither a travel itinerary nor continuous evidence of traffic throughout the time range. Date ranges without exact bounds are marked as approximate. Historical geography remains selective. Multilingual period names, local boundary provenance, disputed interpretations and population and economy series need further coverage.

The journeys draw on UNESCO entries for [Djenné](https://whc.unesco.org/en/list/116/), [Gao](https://whc.unesco.org/en/list/1139/), [Timbuktu](https://whc.unesco.org/en/list/119/), [Marrakesh](https://whc.unesco.org/en/list/331/), [Great Zimbabwe](https://whc.unesco.org/en/list/364/), [Kilwa Kisiwani](https://whc.unesco.org/en/list/144/), [Lamu](https://whc.unesco.org/en/list/1055/) and [Stone Town](https://whc.unesco.org/en/list/173/). Ahmad Baba’s exile and return draw on [Hamadou Adama’s biography](https://doi.org/10.1093/acrefore/9780190277734.013.95). The Mkunazini market entry also uses [the local cathedral history](https://www.zanzibaranglican.or.tz/heritage/).

## Data and privacy

The geometry in [maps.json](../backend/internal/atlas/maps.json) adapts [Historical Basemaps by A. Ourednik](https://github.com/aourednik/historical-basemaps) under [GPL v3](../backend/internal/atlas/LICENSE). The outlines have been simplified, projected to longitude plus 180 and 90 minus latitude, and regrouped by year. Each path uses closed absolute rings. Modern coastlines are derived from [Natural Earth](https://www.naturalearthdata.com/about/terms-of-use/). [Guide entries and citations](../backend/internal/atlas/guide.json) are separate from the geometry. The web Maps panel exports the selected pack and license.

The service builds six map packs from these local files. A regional pack includes whole outlines that intersect its bounding box. Clients validate the UTF-8 byte length, SHA-256, region and version from the authorized catalog before use. Only the public map content is cached on the device. Opening Atlas requires sign-in and any configured PIN. Within an authorized session, downloaded packs can open without connectivity. Bookmarks stay in member-scoped storage and need a connection. No location access, browser map tiles, external map SDK or third-party analytics are used. Source links open externally only by request.

## Verification

The combined local run covered all 15 snapshots in each pack, member isolation, invalid years, integrity checks, Android's locked view, browser search, a guided journey, synchronized zoom, private bookmark creation and removal, and offline access to a region. The timeline was checked at eight viewport widths from 320 to 1440 pixels. The native map gestures and offline files still need physical-device coverage.

## Americas

Open Maps, download Americas v1.2, and choose Journeys. The new Mesoamerican journey visits [Teotihuacán](https://whc.unesco.org/en/list/414/), [Tikal](https://whc.unesco.org/en/list/64/), [Chichén Itzá](https://whc.unesco.org/en/list/483/) and [Mexico City](https://whc.unesco.org/en/list/412/). Compare 1500 with 1600 to see the historical name change and the separate dates of the available boundary maps. The labels use the political transition dated by [INAH](https://www.difusion.inah.gob.mx/images/guias/115_zona-arqueologica-templo-mayor.pdf#page=1) as a display convention. Historical names can coexist.

The other journey connects [Caral](https://whc.unesco.org/en/list/1269/), [Chan Chan](https://whc.unesco.org/en/list/366/), [Cusco](https://whc.unesco.org/en/list/273/), [Machu Picchu](https://whc.unesco.org/en/list/274/) and [Lima](https://whc.unesco.org/en/list/500/). In Chan Chan, select the metalworkers event with Movement enabled to see the endpoints described by [The Metropolitan Museum of Art](https://www.metmuseum.org/ru/toah/ht/08/sanc). The line marks an approximate displacement around 1470. It carries no information about the path travelled.

A guide may provide dated names for a place. These require a named source from the place’s own source list, ascending inclusive dates and no overlapping name periods. A name defaults to the place label outside those periods. Every new stop includes citations in the chronology. Place markers are approximate, and event visibility reflects the selected layers.

## Compare a place

Select **Compare** and open a place in Explore. The guide shows the elapsed time and the historical name and dated events for each year. Only events in visible layers are included. Each side shows the date of its border snapshot when borders are visible. Two different years can share one snapshot. The absence of a dated event indicates a gap in the guide’s coverage or the visible layers. It does not establish an absence of activity.

Selecting a place during comparison preserves both dates. A journey stop can still change the first date. On Android, pull up the information panel to see the comparison.

## Find a region across dates

Open Explore, enable Borders and search for a name such as **Egypt**. Results come from every snapshot in the selected pack. The date beside each region is the closest available match to your current year. Exact names come first. Matches in a broader group use only the dates with that group label.

Open a result and choose a second date under **Maps with this name**. The maps share a camera and highlight every outline bearing that exact label. The count measures distinct dated maps, even when a label has several outlines. A shared label does not establish political continuity or identity. A missing date only means the pack lacks that label for the snapshot.

Search uses a local index of names and source rows. Android decodes outlines on demand and keeps the three most recently used sets of shapes in its map cache.
