# Sources and reuse

- The enclosure meshes, CAD view, concept image, aircraft art, city illustrations and weather art are project assets. The visual collection includes generated artwork. The concept is an illustration of the design intent.
- The four [wall-mounted visualizations](showcase/) are based on photographs of the working prototype. The wall setting is simulated.
- The four photographs in [device](device/) show the physical prototype and its original screen content. The flight photographs include an airline mark displayed on the device. Standalone logo assets are excluded.
- The mobile screenshot comes from the running synthetic feed. The flight card, London postcard and hourly report were exported from Go rendering tests.
- Airport locations are rounded public reference points. The destination collection includes coordinates derived from [OurAirports](https://ourairports.com/data/). Airline names and identifiers support matching. No airline logo files are bundled. The renderer accepts optional, locally supplied artwork under [design/airlines/mono](../design/airlines/mono/).
- [Tinos Bold](../internal/render/fonts/Tinos-Bold.ttf) is bundled with its [SIL Open Font License](../internal/render/fonts/OFL.txt). Other Go dependencies are resolved by Go modules and retain their own licenses.
- Live integrations use [adsb.fi](https://adsb.fi/), [ADSBDB](https://www.adsbdb.com/) and [Open-Meteo](https://open-meteo.com/). Weather values are rounded and weather codes mapped to labels. Open-Meteo data attribution is provided under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Optional flight links point to Flightradar24. No endorsement is implied.

This snapshot is shared for inspection and evaluation. No general license for the project code, artwork or hardware has been selected. Third-party terms continue to apply.
