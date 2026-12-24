/**
 * Byte-faithful port of `tools/MapNavigator/model.py` — the shared path-point data
 * model (recording + editing + export all use it). Numerics defer to {@link module:rounding}.
 *
 * A `PathPoint` is a plain object:
 *   { x:number, y:number, action:number, actions:number[], zone:string, strict:boolean,
 *     required?:true, target_tier?:string, target_deck_y?:number,
 *     find_target?:string, find_text?:string[], find_stop?:string, find_arrive?:number[],
 *     trigger_node?:string, interact_text?:string[]|{node:string}, interact_scan?:string,
 *     interact_rec?:true, auto_portal?:true, suppress_auto_portal?:true }
 * Invariant on `actions`: either `[RUN]` or a list of non-RUN/NONE actions; `action`
 * always mirrors the last element of the normalised chain.
 * @module model
 */

import {roundHalfEven} from "./rounding.js";

/** Action-type enum (parallels `model.ActionType`). Plain numbers — no TS enum. */
export const ActionType = Object.freeze({
  NONE: -1,
  RUN: 0,
  SPRINT: 1,
  JUMP: 2,
  FIGHT: 3,
  INTERACT: 4,
  PORTAL: 5,
  TRANSFER: 6,
  COLLECT: 7,
  DIG: 8,
  NAVMESH: 9,
  FIND: 10,
  TRIGGER: 11,
  JUMP_PAD: 12,
});

const VALID_ACTION_INTS = new Set(Object.values(ActionType));

/** @type {Object<number,string>} node fill colour per action. */
export const ACTION_COLORS = {
  [ActionType.NONE]: "#64748b",
  [ActionType.RUN]: "#2563eb",
  [ActionType.SPRINT]: "#f97316",
  [ActionType.JUMP]: "#00ffff",
  [ActionType.FIGHT]: "#a855f7",
  [ActionType.INTERACT]: "#10b981",
  [ActionType.PORTAL]: "#eab308",
  [ActionType.TRANSFER]: "#ff00ff",
  [ActionType.COLLECT]: "#ff0000",
  [ActionType.DIG]: "#7c2d12",
  [ActionType.NAVMESH]: "#ffffff",
  [ActionType.FIND]: "#e11d48",
  [ActionType.TRIGGER]: "#84cc16",
  [ActionType.JUMP_PAD]: "#f472b6",
};

/** @type {Object<number,string>} display name per action. */
export const ACTION_NAMES = {
  [ActionType.NONE]: "None",
  [ActionType.RUN]: "Run",
  [ActionType.SPRINT]: "Sprint",
  [ActionType.JUMP]: "Jump",
  [ActionType.FIGHT]: "Fight",
  [ActionType.INTERACT]: "Interact",
  [ActionType.PORTAL]: "Portal",
  [ActionType.TRANSFER]: "Transfer",
  [ActionType.COLLECT]: "Collect",
  [ActionType.DIG]: "Dig",
  [ActionType.NAVMESH]: "Navmesh",
  [ActionType.FIND]: "Find",
  [ActionType.TRIGGER]: "Trigger",
  [ActionType.JUMP_PAD]: "JumpPad",
};

/** @type {Object<number,string>} export token per action (RUN..TRIGGER; NONE has none). */
export const ACTION_TOKENS = {
  [ActionType.RUN]: "RUN",
  [ActionType.SPRINT]: "SPRINT",
  [ActionType.JUMP]: "JUMP",
  [ActionType.FIGHT]: "FIGHT",
  [ActionType.INTERACT]: "INTERACT",
  [ActionType.PORTAL]: "PORTAL",
  [ActionType.TRANSFER]: "TRANSFER",
  [ActionType.COLLECT]: "COLLECT",
  [ActionType.DIG]: "DIG",
  [ActionType.NAVMESH]: "NAVMESH",
  [ActionType.FIND]: "FIND",
  [ActionType.TRIGGER]: "TRIGGER",
  [ActionType.JUMP_PAD]: "JUMP_PAD",
};

/** @type {Object<string,number>} upper-case token → action int. */
export const ACTION_NAME_LOOKUP = {
  NONE: ActionType.NONE,
  RUN: ActionType.RUN,
  SPRINT: ActionType.SPRINT,
  JUMP: ActionType.JUMP,
  FIGHT: ActionType.FIGHT,
  INTERACT: ActionType.INTERACT,
  PORTAL: ActionType.PORTAL,
  TRANSFER: ActionType.TRANSFER,
  COLLECT: ActionType.COLLECT,
  DIG: ActionType.DIG,
  NAVMESH: ActionType.NAVMESH,
  FIND: ActionType.FIND,
  TRIGGER: ActionType.TRIGGER,
  JUMP_PAD: ActionType.JUMP_PAD,
};

/** Actions shown in the UI dropdown, in order (RUN..TRIGGER). */
export const ACTION_MENU_TYPES = [
  ActionType.RUN,
  ActionType.SPRINT,
  ActionType.JUMP,
  ActionType.FIGHT,
  ActionType.INTERACT,
  ActionType.PORTAL,
  ActionType.TRANSFER,
  ActionType.JUMP_PAD,
  ActionType.COLLECT,
  ActionType.DIG,
  ActionType.NAVMESH,
  ActionType.FIND,
  ActionType.TRIGGER,
];

/** @type {string[]} dropdown labels matching {@link ACTION_MENU_TYPES}. */
export const ACTION_MENU_NAMES = ACTION_MENU_TYPES.map((t) => ACTION_NAMES[t]);

/** Base-nav display zone → (dir, region, file) under assets/resource/image. */
export const BASE_NAV_ZONE_IMAGE_PARTS = {
  map01base: ["MapLocator", "ValleyIV", "Base.png"],
  map02base: ["MapLocator", "Wuling", "Base.png"],
  base01: ["MapLocator", "OMVBase", "OMVBase01.png"],
  dung01: ["MapLocator", "Dung", "Dung01Base.png"],
  indie_dg005: ["MapLocator", "IndieDg005", "IndieDg005Base.png"],
  indie_dg007: ["MapLocator", "IndieDg007", "IndieDg007Base.png"],
  indie_dg016: ["MapLocator", "IndieDg016", "IndieDg016Base.png"],
};

/** @type {string[]} */
export const BASE_NAV_DISPLAY_ZONE_IDS = Object.keys(BASE_NAV_ZONE_IMAGE_PARTS);

const INVALID_ZONE_IDS = new Set(["NONE", "NULL", "N/A"]);

/**
 * @param {number[]} a
 * @param {number[]} b
 * @returns {boolean}
 */
function arraysEqual(a, b) {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) if (a[i] !== b[i]) return false;
  return true;
}

/**
 * Collapse a chain to non-RUN/NONE actions, or `[RUN]` when nothing survives.
 * @param {number[]} actions
 * @returns {number[]}
 */
function normalizeActionChain(actions) {
  const nonRun = actions.filter((a) => a !== ActionType.NONE && a !== ActionType.RUN);
  return nonRun.length ? nonRun : [ActionType.RUN];
}

/**
 * Lenient parse of an action value (number, enum-name, or UI display name).
 * Mirrors `model.try_parse_action_type` — note booleans are rejected before ints.
 * @param {unknown} value
 * @returns {number|null}
 */
export function tryParseActionType(value) {
  if (typeof value === "boolean") return null;
  if (typeof value === "number") {
    if (Number.isInteger(value)) return VALID_ACTION_INTS.has(value) ? value : null;
    return null; // non-integer float → no match (Python falls through to None)
  }
  if (typeof value !== "string") return null;

  const text = value.trim();
  if (!text) return null;
  if (/^-?\d+$/.test(text)) return tryParseActionType(parseInt(text, 10));

  const upper = text.toUpperCase();
  if (Object.prototype.hasOwnProperty.call(ACTION_NAME_LOOKUP, upper)) return ACTION_NAME_LOOKUP[upper];

  for (const [at, name] of Object.entries(ACTION_NAMES)) {
    if (name.toUpperCase() === upper) return Number(at);
  }
  return null;
}

/**
 * @param {unknown} value
 * @param {number} [def=ActionType.RUN]
 * @returns {number}
 */
export function coerceActionType(value, def = ActionType.RUN) {
  const parsed = tryParseActionType(value);
  return parsed === null ? def : parsed;
}

/**
 * @param {unknown} value
 * @param {number} [def=ActionType.RUN]
 * @returns {number[]}
 */
export function coerceActionChain(value, def = ActionType.RUN) {
  if (Array.isArray(value)) {
    const actions = [];
    for (const item of value) {
      const parsed = tryParseActionType(item);
      if (parsed !== null) actions.push(parsed);
    }
    return normalizeActionChain(actions.length ? actions : [def]);
  }
  return normalizeActionChain([coerceActionType(value, def)]);
}

/**
 * @param {unknown} value
 * @param {string} [def='']
 * @returns {string}
 */
export function normalizeZoneId(value, def = "") {
  if (typeof value !== "string") return def;
  const zoneId = value.trim();
  if (!zoneId) return def;
  if (INVALID_ZONE_IDS.has(zoneId.toUpperCase())) return def;
  return zoneId;
}

/**
 * Match an authored target_deck_y to the nearest probed surface using the runtime's
 * 2 px deck band. Returns that surface's canonical height, or null when none match.
 * @param {Array<{height:number}>} decks
 * @param {unknown} targetDeckY
 * @param {number} [tolerance=2.0]
 * @returns {?number}
 */
export function matchTargetDeckHeight(decks, targetDeckY, tolerance = 2.0) {
  if (typeof targetDeckY !== "number" || !Number.isFinite(targetDeckY)) return null;
  let matched = null;
  let bestDistance = Infinity;
  for (const deck of decks) {
    const height = Number(deck && deck.height);
    if (!Number.isFinite(height)) continue;
    const distance = Math.abs(height - targetDeckY);
    if (distance < bestDistance) {
      matched = height;
      bestDistance = distance;
    }
  }
  return bestDistance <= tolerance ? matched : null;
}

/**
 * @param {PathPoint} point
 * @returns {number[]}
 */
export function getPointActions(point) {
  const fallback = coerceActionType(point.action, ActionType.RUN);
  return coerceActionChain(point.actions, fallback);
}

/**
 * @param {number[]} actions
 * @returns {number}
 */
export function getDisplayAction(actions) {
  const normalized = normalizeActionChain(actions);
  return normalized[normalized.length - 1];
}

/**
 * @param {PathPoint} point
 * @param {number[]} actions
 * @returns {void}
 */
export function setPointActions(point, actions) {
  const normalized = coerceActionChain(actions, ActionType.RUN);
  point.actions = normalized;
  point.action = getDisplayAction(normalized);
}

/**
 * As {@link setPointActions} but records the user's intent: clears `auto_portal`,
 * and flags `suppress_auto_portal` iff the manual chain is exactly `[RUN]`.
 * @param {PathPoint} point
 * @param {number[]} actions
 * @returns {void}
 */
export function setManualPointActions(point, actions) {
  setPointActions(point, actions);
  delete point.auto_portal;
  if (arraysEqual(getPointActions(point), [ActionType.RUN])) {
    point.suppress_auto_portal = true;
  } else {
    delete point.suppress_auto_portal;
  }
}

/**
 * @param {unknown} value
 * @param {boolean} [def=false]
 * @returns {boolean}
 */
export function coerceStrictArrival(value, def = false) {
  if (typeof value === "boolean") return value;
  if (typeof value === "number") {
    if (Number.isInteger(value)) {
      if (value === 0 || value === 1) return Boolean(value);
      return def;
    }
    return def;
  }
  if (typeof value !== "string") return def;

  const text = value.trim().toLowerCase();
  if (["true", "1", "yes", "y", "on"].includes(text)) return true;
  if (["false", "0", "no", "n", "off"].includes(text)) return false;
  return def;
}

/**
 * @param {unknown} value
 * @returns {string} the export token (defaults to "RUN").
 */
export function exportActionToken(value) {
  const token = ACTION_TOKENS[coerceActionType(value)];
  return token === undefined ? "RUN" : token;
}

/**
 * `find_text` accepts one string or a list of non-empty strings; anything else
 * counts as not written. Mirrors `model.coerce_find_text`.
 * @param {unknown} value
 * @returns {string[]}
 */
export function coerceFindText(value) {
  if (typeof value === "string") {
    const text = value.trim();
    return text ? [text] : [];
  }
  if (!Array.isArray(value)) return [];
  const texts = [];
  for (const item of value) {
    if (typeof item !== "string") return [];
    const text = item.trim();
    if (!text) return [];
    texts.push(text);
  }
  return texts;
}

/**
 * The three FIND fields, omitting any that is not written. Mirrors `model.find_fields_of`.
 * @param {PathPoint} point
 * @returns {Object<string, string|string[]>}
 */
export function findFieldsOf(point) {
  const fields = {};
  const target = String(point.find_target === undefined ? "" : point.find_target).trim();
  if (target) fields.find_target = target;
  const texts = coerceFindText(point.find_text);
  if (texts.length) fields.find_text = texts;
  const stop = String(point.find_stop === undefined ? "" : point.find_stop).trim();
  if (stop) fields.find_stop = stop;
  const arrive = coerceFindArrive(point.find_arrive);
  if (arrive.length) fields.find_arrive = arrive;
  return fields;
}

/**
 * `find_arrive` is an `[x, y]` of finite numbers; anything else counts as not written.
 * Mirrors `model.coerce_find_arrive`.
 * @param {unknown} value
 * @returns {number[]}
 */
export function coerceFindArrive(value) {
  if (!Array.isArray(value) || value.length !== 2) return [];
  const numbers = [];
  for (const item of value) {
    if (typeof item !== "number" || !Number.isFinite(item)) return [];
    numbers.push(item);
  }
  return numbers;
}

/**
 * Whether two points carry the same FIND fields, so normalisation never merges
 * two points that would lose one of them. Mirrors the Python merge guard.
 * @param {PathPoint} a
 * @param {PathPoint} b
 * @returns {boolean}
 */
function findFieldsEqual(a, b) {
  const fa = findFieldsOf(a);
  const fb = findFieldsOf(b);
  return (
    (fa.find_target || "") === (fb.find_target || "") &&
    (fa.find_stop || "") === (fb.find_stop || "") &&
    arraysEqual(fa.find_text || [], fb.find_text || []) &&
    arraysEqual(fa.find_arrive || [], fb.find_arrive || [])
  );
}

/**
 * @param {PathPoint} point
 * @returns {string}
 */
export function triggerNodeOf(point) {
  return typeof point.trigger_node === "string" ? point.trigger_node.trim() : "";
}

/**
 * @param {PathPoint} point
 * @returns {Object<string, string|string[]|boolean|{node:string}>}
 */
function interactFieldsOf(point) {
  const fields = {};
  const textNode = point.interact_text?.node;
  const texts = coerceFindText(point.interact_text);
  if (typeof textNode === "string" && textNode.trim()) fields.interact_text = {node: textNode.trim()};
  else if (texts.length) fields.interact_text = texts;
  const scan = String(point.interact_scan || "").trim();
  if (scan) fields.interact_scan = scan;
  if (point.interact_rec === true) fields.interact_rec = true;
  return fields;
}

/**
 * Keep `auto_portal`/`suppress_auto_portal` only while they still describe the
 * point's chain; drop otherwise. Mirrors `model._sync_portal_flags`.
 * @param {PathPoint} point
 * @returns {void}
 */
function syncPortalFlags(point) {
  if (Boolean(point.auto_portal) && arraysEqual(getPointActions(point), [ActionType.PORTAL])) {
    point.auto_portal = true;
  } else {
    delete point.auto_portal;
  }
  if (Boolean(point.suppress_auto_portal) && arraysEqual(getPointActions(point), [ActionType.RUN])) {
    point.suppress_auto_portal = true;
  } else {
    delete point.suppress_auto_portal;
  }
}

/**
 * Base zone name of the map `zone` belongs to; zones missing from the table are their own map.
 * @param {string} zone
 * @param {Object<string, string>} mapZones
 * @returns {string}
 */
export function mapZoneOf(zone, mapZones) {
  return mapZones[zone] || zone;
}

/**
 * Clean every point and auto-insert PORTAL actions at cross-map boundaries.
 * Four passes, ported verbatim from `model.normalize_path_points`:
 *   (A) per-point clean + flag sync, (B) boundary set, (C) boundary auto-PORTAL /
 *   non-boundary revert, (D) merge adjacent duplicates.
 * @param {PathPoint[]} points
 * @param {?Object<string, string>} [mapZones] zone name → base zone name of its map; null leaves boundaries unmarked
 * @returns {PathPoint[]}
 */
export function normalizePathPoints(points, mapZones = {}) {
  /** @type {PathPoint[]} */
  const normalized = [];
  for (const point of points) {
    const actionChain = coerceActionChain(point.actions, coerceActionType(point.action, ActionType.RUN));
    /** @type {PathPoint} */
    const np = {
      x: roundHalfEven(Number(point.x), 2),
      y: roundHalfEven(Number(point.y), 2),
      action: getDisplayAction(actionChain),
      actions: actionChain,
      zone: normalizeZoneId(point.zone === undefined ? "" : point.zone),
      strict: coerceStrictArrival(point.strict, false),
    };
    const targetTier = normalizeZoneId(point.target_tier === undefined ? "" : point.target_tier);
    if (targetTier) np.target_tier = targetTier;
    const rawTargetDeckY = point.target_deck_y;
    if (
      typeof rawTargetDeckY !== "boolean" &&
      rawTargetDeckY !== null &&
      rawTargetDeckY !== undefined &&
      (typeof rawTargetDeckY !== "string" || rawTargetDeckY.trim())
    ) {
      const targetDeckY = Number(rawTargetDeckY);
      if (Number.isFinite(targetDeckY)) np.target_deck_y = targetDeckY;
    }
    if (Boolean(point.required)) np.required = true;
    Object.assign(np, findFieldsOf(point));
    const triggerNode = triggerNodeOf(point);
    if (triggerNode) np.trigger_node = triggerNode;
    Object.assign(np, interactFieldsOf(point));
    if (Boolean(point.auto_portal)) np.auto_portal = true;
    if (Boolean(point.suppress_auto_portal)) np.suppress_auto_portal = true;
    syncPortalFlags(np);
    normalized.push(np);
  }

  /** @type {Set<number>} */
  const boundaryIndices = new Set();
  for (let idx = 0; idx < normalized.length - 1; idx += 1) {
    const currentZone = normalized[idx].zone;
    const nextZone = normalized[idx + 1].zone;
    if (mapZones && currentZone && nextZone && mapZoneOf(currentZone, mapZones) !== mapZoneOf(nextZone, mapZones)) {
      boundaryIndices.add(idx);
      boundaryIndices.add(idx + 1);
    }
  }

  for (let idx = 0; idx < normalized.length; idx += 1) {
    const point = normalized[idx];
    const actions = getPointActions(point);
    const isBoundary = boundaryIndices.has(idx);

    if (isBoundary) {
      if (Boolean(point.suppress_auto_portal)) {
        delete point.auto_portal;
        syncPortalFlags(point);
        continue;
      }
      if (!arraysEqual(actions, [ActionType.PORTAL])) {
        setPointActions(point, [ActionType.PORTAL]);
        point.auto_portal = true;
      }
      syncPortalFlags(point);
      continue;
    }

    if (Boolean(point.auto_portal) && arraysEqual(actions, [ActionType.PORTAL])) {
      setPointActions(point, [ActionType.RUN]);
    }
    delete point.auto_portal;
    delete point.suppress_auto_portal;
  }

  /** @type {PathPoint[]} */
  const merged = [];
  for (const point of normalized) {
    const last = merged[merged.length - 1];
    if (
      last &&
      last.x === point.x &&
      last.y === point.y &&
      last.zone === point.zone &&
      last.strict === point.strict &&
      Boolean(last.required) === Boolean(point.required) &&
      (last.target_tier || "") === (point.target_tier || "") &&
      last.target_deck_y === point.target_deck_y &&
      findFieldsEqual(last, point) &&
      triggerNodeOf(last) === triggerNodeOf(point) &&
      JSON.stringify(interactFieldsOf(last)) === JSON.stringify(interactFieldsOf(point))
    ) {
      const mergedAutoPortal = Boolean(last.auto_portal) || Boolean(point.auto_portal);
      const mergedSuppressed = Boolean(last.suppress_auto_portal) || Boolean(point.suppress_auto_portal);
      setPointActions(last, getPointActions(last).concat(getPointActions(point)));
      if (mergedAutoPortal) last.auto_portal = true;
      if (mergedSuppressed) last.suppress_auto_portal = true;
      syncPortalFlags(last);
      continue;
    }
    merged.push(point);
  }

  return merged;
}
