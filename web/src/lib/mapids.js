export const RASTER_SOURCE_ID = 'kanarche-raster'
export const RASTER_LAYER_ID = 'kanarche-raster-base'

export const SOURCE_ID = 'kanarche-data'
export const LAYER_ID = 'kanarche-markers'
export const OFFICIAL_LAYER_ID = 'kanarche-markers-official'
export const OFFICIAL_IMAGE_ID = 'kanarche-diamond'
// Hollow ring drawn over stations flagged faulty for the current layer.
export const FAULTY_LAYER_ID = 'kanarche-markers-faulty'
export const LABEL_LAYER_ID = 'kanarche-marker-labels'

// The official stations as diamonds with their values, drawn in place of the grid for a gas.
export const GAS_LAYER_ID = 'kanarche-gas'
export const GAS_LABEL_LAYER_ID = 'kanarche-gas-labels'

// DOM event dispatched on the map container after every data-layer repaint.
export const PAINT_EVENT = 'kanarche:paint'

export const HEX_SOURCE_ID = 'kanarche-hexes'
export const HEX_LAYER_ID = 'kanarche-hex-fill'
export const HEX_OUTLINE_LAYER_ID = 'kanarche-hex-outline'
export const HEX_POINT_LAYER_ID = 'kanarche-hex-point'
export const HEX_LABEL_LAYER_ID = 'kanarche-hex-labels'
// The tilted view's columns: a copy of the hex cells, filled only while the map is pitched.
export const HEX_COLUMN_SOURCE_ID = 'kanarche-hex-columns'
export const HEX_EXTRUSION_LAYER_ID = 'kanarche-hex-extrusion'
