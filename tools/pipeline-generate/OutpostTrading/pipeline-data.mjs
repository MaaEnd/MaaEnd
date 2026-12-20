import {outpostTradingLocations} from "./model.mjs";

export default outpostTradingLocations.map((location) => ({
    RegionPrefix: location.RegionPrefix,
    LocationId: location.LocationId,
    LocationDesc: location.LocationDesc,
    TextExpected: location.TextExpected,
}));
