package domain

import (
	"math"
	"strings"
	"sync"
	"time"
)

// Story is a minute-resolution postcard. DistanceKm estimates the great-circle
// distance between airports, never distance from the private observer.
type Story struct {
	Weather    *Weather `json:"weather,omitempty"`
	City       string   `json:"city"`
	Country    string   `json:"country"`
	Airport    string   `json:"airport"`
	Origin     string   `json:"origin"`
	LocalTime  string   `json:"localTime"`
	LocalDate  string   `json:"localDate"`
	Timezone   string   `json:"timezone"`
	Flight     string   `json:"flight"`
	DistanceKm int      `json:"distanceKm"`
	Art        string   `json:"art"`
	Landmark   string   `json:"landmark"`
	Caption    string   `json:"caption"`
}

type storyAirport struct {
	city, country, zone, art string
	lat, lon                 float64
}

// Rounded public airport locations for display estimates. HEL is origin-only.
var storyAirports = map[string]storyAirport{
	"DUS": {"Dusseldorf", "Germany", "Europe/Berlin", "dus", 51.29, 6.77},
	"MAN": {"Manchester", "United Kingdom", "Europe/London", "man", 53.35, -2.28},
	"LUX": {"Luxembourg", "Luxembourg", "Europe/Luxembourg", "lux", 49.63, 6.21},
	"INN": {"Innsbruck", "Austria", "Europe/Vienna", "inn", 47.26, 11.34},
	"TRN": {"Turin", "Italy", "Europe/Rome", "trn", 45.20, 7.65},
	"ALC": {"Alicante", "Spain", "Europe/Madrid", "alc", 38.28, -0.56},
	"AYT": {"Antalya", "Turkey", "Europe/Istanbul", "ayt", 36.90, 30.80},
	"CHQ": {"Chania", "Greece", "Europe/Athens", "chq", 35.53, 24.15},
	"FNC": {"Funchal", "Portugal", "Atlantic/Madeira", "fnc", 32.70, -16.77},
	"VCE": {"Venice", "Italy", "Europe/Rome", "vce", 45.51, 12.35},
	"BLQ": {"Bologna", "Italy", "Europe/Rome", "blq", 44.54, 11.29},
	"VRN": {"Verona", "Italy", "Europe/Rome", "vrn", 45.39, 10.89},
	"NAP": {"Naples", "Italy", "Europe/Rome", "nap", 40.89, 14.29},
	"DBV": {"Dubrovnik", "Croatia", "Europe/Zagreb", "dbv", 42.56, 18.27},
	"SPU": {"Split", "Croatia", "Europe/Zagreb", "spu", 43.54, 16.30},
	"LJU": {"Ljubljana", "Slovenia", "Europe/Ljubljana", "lju", 46.22, 14.46},
	"OTP": {"Bucharest", "Romania", "Europe/Bucharest", "otp", 44.57, 26.10},
	"RHO": {"Rhodes", "Greece", "Europe/Athens", "rho", 36.41, 28.09},
	"TFS": {"Tenerife", "Spain", "Atlantic/Canary", "tfs", 28.04, -16.57},
	"SZG": {"Salzburg", "Austria", "Europe/Vienna", "szg", 47.79, 13.00},
	"PSA": {"Pisa", "Italy", "Europe/Rome", "psa", 43.68, 10.39},
	"OPO": {"Porto", "Portugal", "Europe/Lisbon", "opo", 41.25, -8.68},
	"FAO": {"Faro", "Portugal", "Europe/Lisbon", "fao", 37.02, -7.97},
	"JTR": {"Santorini", "Greece", "Europe/Athens", "jtr", 36.40, 25.48},
	"CFU": {"Corfu", "Greece", "Europe/Athens", "cfu", 39.60, 19.91},
	"HER": {"Heraklion", "Greece", "Europe/Athens", "her", 35.34, 25.18},
	"LCA": {"Larnaca", "Cyprus", "Asia/Nicosia", "lca", 34.88, 33.62},
	"LPA": {"Gran Canaria", "Spain", "Atlantic/Canary", "lpa", 27.93, -15.39},
	"BOJ": {"Burgas", "Bulgaria", "Europe/Sofia", "boj", 42.57, 27.52},
	"TRD": {"Trondheim", "Norway", "Europe/Oslo", "trd", 63.46, 10.92},
	"VBY": {"Visby", "Sweden", "Europe/Stockholm", "vby", 57.66, 18.35},
	"BOO": {"Bodo", "Norway", "Europe/Oslo", "boo", 67.27, 14.37},
	"KKN": {"Kirkenes", "Norway", "Europe/Oslo", "kkn", 69.73, 29.89},
	"URE": {"Kuressaare", "Estonia", "Europe/Tallinn", "ure", 58.23, 22.51},
	"FLR": {"Florence", "Italy", "Europe/Rome", "flr", 43.81, 11.20},
	"VLC": {"Valencia", "Spain", "Europe/Madrid", "vlc", 39.49, -0.48},
	"SOF": {"Sofia", "Bulgaria", "Europe/Sofia", "sof", 42.70, 23.42},
	"MLA": {"Valletta", "Malta", "Europe/Malta", "mla", 35.85, 14.49},
	"YYZ": {"Toronto", "Canada", "America/Toronto", "yyz", 43.68, -79.63},
	"PMI": {"Palma", "Spain", "Europe/Madrid", "pmi", 39.55, 2.74},
	"JOE": {"Joensuu", "Finland", "Europe/Helsinki", "joe", 62.66, 29.62},
	"JYV": {"Jyvaskyla", "Finland", "Europe/Helsinki", "jyv", 62.40, 25.68},
	"KAJ": {"Kajaani", "Finland", "Europe/Helsinki", "kaj", 64.29, 27.69},
	"KEM": {"Kemi", "Finland", "Europe/Helsinki", "kem", 65.78, 24.58},
	"KOK": {"Kokkola", "Finland", "Europe/Helsinki", "kok", 63.72, 23.14},
	"KUO": {"Kuopio", "Finland", "Europe/Helsinki", "kuo", 63.01, 27.80},
	"KAO": {"Kuusamo", "Finland", "Europe/Helsinki", "kao", 65.99, 29.24},
	"MHQ": {"Mariehamn", "Finland", "Europe/Helsinki", "mhq", 60.12, 19.90},
	"POR": {"Pori", "Finland", "Europe/Helsinki", "por", 61.46, 21.80},
	"SVL": {"Savonlinna", "Finland", "Europe/Helsinki", "svl", 61.94, 28.95},
	"TMP": {"Tampere", "Finland", "Europe/Helsinki", "tmp", 61.41, 23.60},
	"TKU": {"Turku", "Finland", "Europe/Helsinki", "tku", 60.51, 22.26},
	"VAA": {"Vaasa", "Finland", "Europe/Helsinki", "vaa", 63.05, 21.76},
	"BGO": {"Bergen", "Norway", "Europe/Oslo", "bgo", 60.29, 5.22},
	"SVG": {"Stavanger", "Norway", "Europe/Oslo", "svg", 58.88, 5.64},
	"TOS": {"Tromso", "Norway", "Europe/Oslo", "tos", 69.68, 18.92},
	"GOT": {"Gothenburg", "Sweden", "Europe/Stockholm", "got", 57.66, 12.28},
	"UME": {"Umea", "Sweden", "Europe/Stockholm", "ume", 63.79, 20.28},
	"TAY": {"Tartu", "Estonia", "Europe/Tallinn", "tay", 58.31, 26.69},
	"BUD": {"Budapest", "Hungary", "Europe/Budapest", "bud", 47.43, 19.26},
	"HAM": {"Hamburg", "Germany", "Europe/Berlin", "ham", 53.63, 9.99},
	"EDI": {"Edinburgh", "United Kingdom", "Europe/London", "edi", 55.95, -3.37},
	"GDN": {"Gdansk", "Poland", "Europe/Warsaw", "gdn", 54.38, 18.47},
	"KRK": {"Krakow", "Poland", "Europe/Warsaw", "krk", 50.08, 19.78},
	"GVA": {"Geneva", "Switzerland", "Europe/Zurich", "gva", 46.24, 6.11},
	"MXP": {"Milan", "Italy", "Europe/Rome", "mxp", 45.63, 8.73},
	"NCE": {"Nice", "France", "Europe/Paris", "nce", 43.66, 7.22},
	"NGO": {"Nagoya", "Japan", "Asia/Tokyo", "ngo", 34.86, 136.80},
	"HKT": {"Phuket", "Thailand", "Asia/Bangkok", "hkt", 8.11, 98.32},
	"MIA": {"Miami", "United States", "America/New_York", "mia", 25.80, -80.29},
	"PKX": {"Beijing", "China", "Asia/Shanghai", "pek", 39.50, 116.41},
	"SAW": {"Istanbul", "Turkey", "Europe/Istanbul", "ist", 40.90, 29.31},
	"CRL": {"Brussels", "Belgium", "Europe/Brussels", "bru", 50.46, 4.46},
	"WMI": {"Warsaw", "Poland", "Europe/Warsaw", "waw", 52.45, 20.65},
	"HEL": {"Helsinki", "Finland", "Europe/Helsinki", "", 60.32, 24.95},
	"LHR": {"London", "United Kingdom", "Europe/London", "london", 51.47, -0.45},
	"LGW": {"London", "United Kingdom", "Europe/London", "london", 51.15, -0.18},
	"STN": {"London", "United Kingdom", "Europe/London", "london", 51.89, 0.24},
	"LCY": {"London", "United Kingdom", "Europe/London", "london", 51.51, 0.05},
	"LTN": {"London", "United Kingdom", "Europe/London", "london", 51.87, -0.37},
	"CDG": {"Paris", "France", "Europe/Paris", "paris", 49.01, 2.55},
	"ORY": {"Paris", "France", "Europe/Paris", "paris", 48.73, 2.36},
	"HND": {"Tokyo", "Japan", "Asia/Tokyo", "tokyo", 35.55, 139.78},
	"NRT": {"Tokyo", "Japan", "Asia/Tokyo", "tokyo", 35.77, 140.39},
	"PVG": {"Shanghai", "China", "Asia/Shanghai", "shanghai", 31.14, 121.81},
	"SHA": {"Shanghai", "China", "Asia/Shanghai", "shanghai", 31.20, 121.34},
	"JFK": {"New York", "United States", "America/New_York", "newyork", 40.64, -73.78},
	"EWR": {"New York", "United States", "America/New_York", "newyork", 40.69, -74.17},
	"LGA": {"New York", "United States", "America/New_York", "newyork", 40.78, -73.87},
	"FCO": {"Rome", "Italy", "Europe/Rome", "rome", 41.80, 12.25},
	"CIA": {"Rome", "Italy", "Europe/Rome", "rome", 41.80, 12.59},
	"ARN": {"Stockholm", "Sweden", "Europe/Stockholm", "arn", 59.65, 17.92},
	"OSL": {"Oslo", "Norway", "Europe/Oslo", "osl", 60.19, 11.10},
	"CPH": {"Copenhagen", "Denmark", "Europe/Copenhagen", "cph", 55.62, 12.66},
	"KEF": {"Reykjavik", "Iceland", "Atlantic/Reykjavik", "kef", 63.99, -22.61},
	"OUL": {"Oulu", "Finland", "Europe/Helsinki", "oul", 64.93, 25.35},
	"RVN": {"Rovaniemi", "Finland", "Europe/Helsinki", "rvn", 66.56, 25.83},
	"IVL": {"Ivalo", "Finland", "Europe/Helsinki", "ivl", 68.61, 27.41},
	"KTT": {"Kittila", "Finland", "Europe/Helsinki", "ktt", 67.70, 24.85},
	"TLL": {"Tallinn", "Estonia", "Europe/Tallinn", "tll", 59.41, 24.83},
	"RIX": {"Riga", "Latvia", "Europe/Riga", "rix", 56.92, 23.97},
	"VNO": {"Vilnius", "Lithuania", "Europe/Vilnius", "vno", 54.63, 25.29},
	"WAW": {"Warsaw", "Poland", "Europe/Warsaw", "waw", 52.17, 20.97},
	"BER": {"Berlin", "Germany", "Europe/Berlin", "ber", 52.37, 13.50},
	"FRA": {"Frankfurt", "Germany", "Europe/Berlin", "fra", 50.04, 8.56},
	"MUC": {"Munich", "Germany", "Europe/Berlin", "muc", 48.35, 11.79},
	"AMS": {"Amsterdam", "Netherlands", "Europe/Amsterdam", "ams", 52.31, 4.76},
	"BRU": {"Brussels", "Belgium", "Europe/Brussels", "bru", 50.90, 4.48},
	"ZRH": {"Zurich", "Switzerland", "Europe/Zurich", "zrh", 47.46, 8.55},
	"VIE": {"Vienna", "Austria", "Europe/Vienna", "vie", 48.11, 16.57},
	"PRG": {"Prague", "Czechia", "Europe/Prague", "prg", 50.10, 14.26},
	"DUB": {"Dublin", "Ireland", "Europe/Dublin", "dub", 53.42, -6.27},
	"MAD": {"Madrid", "Spain", "Europe/Madrid", "mad", 40.47, -3.56},
	"BCN": {"Barcelona", "Spain", "Europe/Madrid", "bcn", 41.30, 2.08},
	"AGP": {"Malaga", "Spain", "Europe/Madrid", "agp", 36.67, -4.50},
	"LIS": {"Lisbon", "Portugal", "Europe/Lisbon", "lis", 38.77, -9.13},
	"ATH": {"Athens", "Greece", "Europe/Athens", "ath", 37.94, 23.94},
	"IST": {"Istanbul", "Turkey", "Europe/Istanbul", "ist", 41.28, 28.75},
	"DOH": {"Doha", "Qatar", "Asia/Qatar", "doh", 25.27, 51.61},
	"DXB": {"Dubai", "United Arab Emirates", "Asia/Dubai", "dxb", 25.25, 55.36},
	"DEL": {"Delhi", "India", "Asia/Kolkata", "del", 28.56, 77.10},
	"BKK": {"Bangkok", "Thailand", "Asia/Bangkok", "bkk", 13.69, 100.75},
	"SIN": {"Singapore", "Singapore", "Asia/Singapore", "sin", 1.36, 103.99},
	"HKG": {"Hong Kong", "China", "Asia/Hong_Kong", "hkg", 22.31, 113.92},
	"PEK": {"Beijing", "China", "Asia/Shanghai", "pek", 40.08, 116.58},
	"ICN": {"Seoul", "South Korea", "Asia/Seoul", "icn", 37.46, 126.44},
	"KIX": {"Osaka", "Japan", "Asia/Tokyo", "kix", 34.43, 135.24},
	"LAX": {"Los Angeles", "United States", "America/Los_Angeles", "lax", 33.94, -118.41},
	"SEA": {"Seattle", "United States", "America/Los_Angeles", "sea", 47.45, -122.31},
	"ORD": {"Chicago", "United States", "America/Chicago", "ord", 41.97, -87.91},
	"DFW": {"Dallas", "United States", "America/Chicago", "dfw", 32.90, -97.04},
}

var storyScenes = map[string]struct{ landmark, caption string }{
	"dus":      {"Rhine Tower", "The Rhine Tower overlooks the curves of Media Harbour."},
	"man":      {"Town Hall", "A Gothic clock tower rises above Albert Square."},
	"lux":      {"Adolphe Bridge", "A stone arch spans the green valley of the Petrusse."},
	"inn":      {"River Inn", "Snowy peaks frame a row of houses along the Inn."},
	"trn":      {"Mole Antonelliana", "A cinema museum lies beneath the city's tallest spire."},
	"alc":      {"Santa Barbara Castle", "Castle walls follow the ridge above Postiguet Beach."},
	"ayt":      {"Old Harbour", "Masts in the old harbour echo the fluted minaret."},
	"chq":      {"Venetian Harbour", "A lighthouse marks the end of the long harbour wall."},
	"fnc":      {"Funchal Cable Car", "Cable cars climb from the waterfront towards Monte."},
	"vce":      {"Rialto Bridge", "Shops line the bridge over the Grand Canal."},
	"blq":      {"Two Towers", "The shorter of the two towers leans farther."},
	"vrn":      {"Verona Arena", "Opera fills this Roman arena on summer nights."},
	"nap":      {"Castel dell'Ovo", "An old legend puts a magic egg beneath the castle."},
	"dbv":      {"City Walls", "Stone walls wrap around the old town by the Adriatic."},
	"spu":      {"Diocletian's Palace", "People still live inside a Roman emperor's palace."},
	"lju":      {"Dragon Bridge", "Four winged dragons guard the ends of the bridge."},
	"otp":      {"Palace of Parliament", "A contemporary art museum shares this vast palace."},
	"rho":      {"Mandraki Harbour", "Windmills once ground grain brought in by sea."},
	"tfs":      {"Mount Teide", "Spain's highest peak rises from an Atlantic island."},
	"szg":      {"Hohensalzburg Fortress", "A hilltop fortress looks out over the old town."},
	"psa":      {"Leaning Tower", "Soft ground made the bell tower lean as it grew."},
	"opo":      {"Dom Luis I Bridge", "Two decks cross the Douro on a single iron arch."},
	"fao":      {"Arco da Vila", "White storks nest above the gate to the old town."},
	"jtr":      {"Oia", "Clifftop homes overlook a flooded volcanic crater."},
	"cfu":      {"Vlacherna Monastery", "A narrow causeway leads to a tiny island monastery."},
	"her":      {"Knossos Palace", "Minoan columns grow wider towards the top."},
	"lca":      {"Larnaca Salt Lake", "Flamingos gather here as winter rains fill the lake."},
	"lpa":      {"Maspalomas Lighthouse", "Atlantic winds reshape the dunes by the lighthouse."},
	"boj":      {"Burgas Pier", "The pier takes walkers out over the Black Sea."},
	"trd":      {"Nidelva Wharves", "Wooden warehouses stand on stilts along the Nidelva."},
	"vby":      {"Visby City Wall", "Roses bloom beside the old walls of this Baltic port."},
	"boo":      {"Saltstraumen", "Tides squeeze through a narrow strait and form eddies."},
	"kkn":      {"King Crab", "King crabs roam the seabed beneath the fishing boats."},
	"ure":      {"Kuressaare Castle", "A moat mirrors the towers of a bishop's castle."},
	"flr":      {"Florence Cathedral", "A hidden inner dome supports the famous outer shell."},
	"vlc":      {"Hemisferic", "The curved roof and its reflection form a giant eye."},
	"sof":      {"Alexander Nevsky Cathedral", "Golden domes rise above the cathedral's stone arches."},
	"mla":      {"Valletta Waterfront", "Fortified walls rise straight from the harbour."},
	"yyz":      {"CN Tower", "Sailboats glide past the CN Tower on Lake Ontario."},
	"pmi":      {"La Seu", "The cathedral casts its reflection in the Parc de la Mar."},
	"joe":      {"Pielisjoki", "Wooden houses line the river on its way to Lake Pyhaselka."},
	"jyv":      {"Kuokkala Bridge", "The bridge draws a bright line across Lake Jyvasjarvi."},
	"kaj":      {"Kajaani Castle", "Stone walls trace the old castle on a river island."},
	"kem":      {"Icebreaker", "An icebreaker leaves a dark channel in the frozen sea."},
	"kok":      {"Neristan", "A walk through Neristan leads past wooden courtyards."},
	"kuo":      {"Puijo Tower", "The tower looks out over a maze of lakes and islands."},
	"kao":      {"Ruka", "The ski jump rises above the snowy forests of Ruka."},
	"mhq":      {"Pommern", "Four masts rise from a sailing ship in the west harbour."},
	"por":      {"Yyteri", "Beach grass holds the dunes above the Baltic shore."},
	"svl":      {"Olavinlinna", "In summer, opera fills the courtyard of this island castle."},
	"tmp":      {"Nasinneula", "From the tower, two lakes frame the city of Tampere."},
	"tku":      {"Turku Castle", "A medieval castle guards the mouth of the Aura River."},
	"vaa":      {"Replot Bridge", "The bridge leads from the mainland into the archipelago."},
	"bgo":      {"Bryggen", "Narrow alleys run behind the wooden houses on the quay."},
	"svg":      {"Preikestolen", "A flat stone ledge hangs high above the Lysefjord."},
	"tos":      {"Arctic Cathedral", "The sharp roof echoes the peaks across the sound."},
	"got":      {"City trams", "Blue and white trams rattle through the city streets."},
	"ume":      {"Ume River", "Pale birch trunks frame a walk beside the Ume River."},
	"tay":      {"Town Hall", "A clock tower watches over the cobbles of the square."},
	"bud":      {"Parliament", "The dome of Parliament rises on the Pest bank of the Danube."},
	"ham":      {"Elbphilharmonie", "A wave of glass crowns an old warehouse on the Elbe."},
	"edi":      {"Edinburgh Castle", "The castle stands on the remains of an ancient volcano."},
	"gdn":      {"The Crane", "Traders once lifted cargo here with giant treadwheels."},
	"krk":      {"St Mary's Basilica", "A trumpet call rings out from the taller tower."},
	"gva":      {"Jet d'Eau", "The wind carries a fine mist across the lake."},
	"mxp":      {"Duomo", "A forest of marble spires rises over the square."},
	"nce":      {"Bay of Angels", "A long promenade follows the curve of the pebble beach."},
	"ngo":      {"Nagoya Castle", "Two golden tiger-fish perch on the castle roof."},
	"hkt":      {"Phang Nga Bay", "Longtail boats slip between steep limestone islands."},
	"mia":      {"Ocean Drive", "Palm shadows cross the Art Deco facades of Ocean Drive."},
	"arn":      {"Gamla Stan", "Church spires rise above the quays of Gamla Stan."},
	"osl":      {"Oslo Opera House", "Walk up the opera house roof for a view of the fjord."},
	"cph":      {"Nyhavn", "Tall masts line the canal beside Nyhavn's narrow houses."},
	"kef":      {"Hallgrimskirkja", "The church steps up like columns of volcanic rock."},
	"oul":      {"Market Square", "A bronze policeman stands watch over the market square."},
	"rvn":      {"Lumberjack's Candle Bridge", "Twin lights crown the bridge over the Kemijoki River."},
	"ivl":      {"Ivalo River", "On a still winter night, look for aurora over the river."},
	"ktt":      {"Levi Fell", "Ski trails wind down Levi Fell through snowy pines."},
	"tll":      {"Old Town", "Round watchtowers trace the edge of Tallinn's old town."},
	"rix":      {"House of the Black Heads", "A stepped gable frames the clock on Town Hall Square."},
	"vno":      {"Gediminas Tower", "Climb the hill for a view over the old town rooftops."},
	"waw":      {"Palace of Culture and Science", "A slender spire tops the palace at the heart of Warsaw."},
	"ber":      {"Brandenburg Gate", "Four bronze horses pull a chariot above the gate."},
	"fra":      {"River Main", "The Main mirrors the towers of the banking district."},
	"muc":      {"New Town Hall", "Figures dance in the town hall clock above Marienplatz."},
	"ams":      {"Canal Ring", "Look for a different gable on each narrow canal house."},
	"bru":      {"Atomium", "Nine spheres form a giant model of an iron crystal."},
	"zrh":      {"Grossmunster", "Twin towers stand above the banks of the Limmat."},
	"vie":      {"St Stephen's Cathedral", "Zigzags of glazed tiles run across the cathedral roof."},
	"prg":      {"Charles Bridge", "Stone saints line the walk across the Vltava."},
	"dub":      {"Ha'penny Bridge", "A halfpenny once paid your fare across the Liffey."},
	"mad":      {"Puerta de Alcala", "Five openings pierce the old gateway to Madrid."},
	"bcn":      {"Sagrada Familia", "Inside the basilica, columns branch like forest trees."},
	"agp":      {"Alcazaba", "Fortress walls climb the hillside above the port."},
	"lis":      {"Lisbon Tram", "Listen for the tram bell around a steep street corner."},
	"ath":      {"Parthenon", "Marble columns crown the rocky hill of the Acropolis."},
	"ist":      {"Blue Mosque", "Blue tiles give the mosque its familiar nickname."},
	"doh":      {"Fanar", "A spiral minaret rises behind the wooden boats."},
	"dxb":      {"Burj Khalifa", "The tower narrows in steps to a needle above Dubai."},
	"del":      {"India Gate", "The arch stands at the end of a broad avenue of lawns."},
	"bkk":      {"Wat Arun", "Porcelain mosaics cover the riverside Temple of Dawn."},
	"sin":      {"Marina Bay Sands", "A rooftop garden spans three towers on Marina Bay."},
	"hkg":      {"Victoria Harbour", "Junk sails cross the skyline of Victoria Harbour."},
	"pek":      {"Temple of Heaven", "Three round roofs rise above a white marble terrace."},
	"icn":      {"N Seoul Tower", "A cable car climbs Namsan toward the tower."},
	"kix":      {"Osaka Castle", "Layered roofs rise above the castle's stone ramparts."},
	"lax":      {"Griffith Observatory", "The observatory looks out over a sea of city lights."},
	"sea":      {"Space Needle", "On clear days Mount Rainier rises beyond the skyline."},
	"ord":      {"Cloud Gate", "The curved steel of Cloud Gate bends the city skyline."},
	"dfw":      {"Reunion Tower", "A glowing sphere marks the skyline after sunset."},
	"london":   {"Big Ben", "Big Ben is the bell inside the clock tower by the Thames."},
	"paris":    {"Eiffel Tower", "The Eiffel Tower first welcomed visitors at the 1889 fair."},
	"tokyo":    {"Mount Fuji", "On clear mornings, Mount Fuji appears west of Tokyo."},
	"shanghai": {"Oriental Pearl Tower", "The Huangpu River separates the Bund from Pudong."},
	"newyork":  {"Statue of Liberty", "The statue arrived in New York in pieces from France."},
	"rome":     {"Colosseum", "Roman crowds once gathered here to watch gladiators."},
}

var storyZones sync.Map

func DestinationStory(r RecentFlight, now time.Time) *Story {
	code := func(v *string) string {
		if v == nil {
			return ""
		}
		return strings.ToUpper(strings.TrimSpace(*v))
	}
	dest, origin := code(r.Destination), code(r.Origin)
	a, ok := storyAirports[dest]
	if !ok || a.city == "Helsinki" || dest == origin {
		return nil
	}
	zone, ok := storyZones.Load(a.zone)
	if !ok {
		loc, err := time.LoadLocation(a.zone)
		if err != nil {
			return nil
		}
		zone, _ = storyZones.LoadOrStore(a.zone, loc)
	}
	local := now.In(zone.(*time.Location))
	scene := storyScenes[a.art]
	s := &Story{City: a.city, Country: a.country, Airport: dest, Origin: origin, LocalTime: local.Format("15:04"), LocalDate: local.Format(time.DateOnly), Timezone: a.zone, Flight: code(r.FlightNo), Art: a.art, Landmark: scene.landmark, Caption: scene.caption}
	if s.Flight == "" {
		s.Flight = code(r.Callsign)
	}
	if start, ok := storyAirports[origin]; ok {
		h := Home{Lat: start.lat, Lon: start.lon}
		s.DistanceKm = int(math.Round(h.distance(Observation{Lat: &a.lat, Lon: &a.lon})))
	}
	return s
}

func StoryAirportPoint(code string) (float64, float64, bool) {
	a, ok := storyAirports[code]
	return a.lat, a.lon, ok && code != "HEL"
}
