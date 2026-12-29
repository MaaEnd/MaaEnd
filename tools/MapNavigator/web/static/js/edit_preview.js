import {normalizeZoneId} from "./model.js";

/**
 * Select the offline preview start and the authored targets sent to MapNavigator.
 * A manual start is preview-only, so every authored point remains a target. Without
 * one, the first authored point represents the already-reached start for compatibility.
 *
 * @param {Object[]} points current authored segment
 * @param {?{position:number[],positionZone:string}} explicitStart preview start in its original zone frame
 * @returns {{ok:true,position:number[],positionZone:string,startDeckY:?number,targets:Object[],explicit:boolean}|{ok:false,error:string}}
 */
export function buildEditPreviewPlan(points, explicitStart = null) {
  const authored = Array.isArray(points) ? points : [];
  if (explicitStart) {
    if (authored.length < 1) {
      return {ok: false, error: "请先添加至少一个目标路点再规划。"};
    }
    const positionZone = normalizeZoneId(explicitStart.positionZone);
    const position = Array.isArray(explicitStart.position) ? explicitStart.position.slice(0, 2) : [];
    if (position.length < 2 || !position.every(Number.isFinite) || !positionZone) {
      return {ok: false, error: "手动规划起点缺少有效坐标或区域。"};
    }
    return {
      ok: true,
      position,
      positionZone,
      startDeckY: null,
      targets: authored.slice(),
      explicit: true,
    };
  }

  if (authored.length < 2) {
    return {ok: false, error: "当前片段至少需要两个路点，或先在地图上设置规划起点。"};
  }
  const start = authored[0];
  const positionZone = normalizeZoneId(start.target_tier || start.zone);
  if (!positionZone) {
    return {ok: false, error: "当前片段缺少起点区域，无法交给运行时规划。"};
  }
  return {
    ok: true,
    position: [start.x, start.y],
    positionZone,
    // The first authored point is already reached in the compatibility preview mode,
    // so its chosen deck belongs to the preview start rather than a removed target.
    startDeckY: Number.isFinite(start.target_deck_y) ? start.target_deck_y : null,
    targets: authored.slice(1),
    explicit: false,
  };
}

/**
 * Normalize a successful runtime response into the overlay's route shape.
 * @param {Object} result `/api/route-preview` response
 * @returns {{points:Array, walk_segments:Array, zipline_segments:Array, rope_segments:Array, boat_segments:Array, lifter_segments:Array, jump_pad_segments:Array, move_jump_segments:Array, lotus_segments:Array, diagnostics:Array, zipline:Object}}
 */
export function routePreviewData(result) {
  return {
    points: result.points || [],
    walk_segments: result.walk_segments || [],
    zipline_segments: result.zipline_segments || [],
    rope_segments: result.rope_segments || [],
    boat_segments: result.boat_segments || [],
    lifter_segments: result.lifter_segments || [],
    jump_pad_segments: result.jump_pad_segments || [],
    move_jump_segments: result.move_jump_segments || [],
    lotus_segments: result.lotus_segments || [],
    diagnostics: result.diagnostics || [],
    zipline: result.zipline || {},
  };
}

/**
 * User-facing summary shared by every runtime route preview.
 * @param {ReturnType<typeof routePreviewData>} route
 * @param {Object} result the raw response (`expanded_waypoints`)
 * @param {string} subject what was planned, leading the sentence
 * @returns {[string, string]} status text and color
 */
export function routePreviewStatus(route, result, subject) {
  const hops = route.zipline_segments.length;
  const ropes = (route.rope_segments || []).length;
  const boats = (route.boat_segments || []).length;
  const lifters = (route.lifter_segments || []).length;
  const jumpPads = (route.jump_pad_segments || []).length;
  const moveJumps = (route.move_jump_segments || []).length;
  const lotusHops = (route.lotus_segments || []).reduce((sum, segment) => sum + segment.pads.length - 1, 0);
  const expanded = result.expanded_waypoints || route.points.length;
  const ropeNote = ropes > 0 ? `坐 ${ropes} 次升降索，` : "";
  const boatNote = boats > 0 ? `坐 ${boats} 次竹筏，` : "";
  const lifterNote = lifters > 0 ? `坐 ${lifters} 次升降梯，` : "";
  const jumpPadNote = jumpPads > 0 ? `踩 ${jumpPads} 次跳台，` : "";
  const moveJumpNote = moveJumps > 0 ? `跑跳 ${moveJumps} 次，` : "";
  const lotusNote = lotusHops > 0 ? `跳荷叶 ${lotusHops} 次，` : "";
  const expandNote = `${ropeNote}${boatNote}${lifterNote}${jumpPadNote}${moveJumpNote}${lotusNote}展开为 ${expanded} 个运行时路点。`;
  if (hops > 0) {
    return [`${subject}：采用 ${hops} 跳滑索，${expandNote}`, "#10b981"];
  }
  const rides = ropes + boats + lifters + jumpPads + moveJumps + lotusHops > 0;
  const fallback = rides ? `未用滑索，${expandNote}` : "已回退为步行路线。";
  if (route.zipline.account_unknown) {
    return [`${subject}：没有可用于规划的账号记录，${fallback}`, "#f59e0b"];
  }
  if (route.zipline.no_data) {
    return [`${subject}：当前区域没有可用的滑索记录，${fallback}`, "#f59e0b"];
  }
  if (route.zipline.not_chosen) {
    return rides
      ? [`${subject}：滑索没有显著优于当前路线，${expandNote}`, "#10b981"]
      : [`${subject}：滑索没有显著优于步行，运行时会采用当前步行路线。`, "#10b981"];
  }
  return [`${subject}：${expandNote}`, "#10b981"];
}

/**
 * A runtime preview (base px) as the overlay's `editPreview` view model.
 * @param {?ReturnType<typeof routePreviewData>} route
 * @param {?Object} failure runtime failure with its segment / gap endpoints
 * @param {(point:number[]) => number[]} project base px → display frame
 * @param {{diagnostics?:Array, debugOptions?:Object}} [extras] diagnostics already in the display
 *   frame, and which diagnostic layers to draw
 * @returns {?Object} null when there is neither a route nor a failure
 */
export function routePreviewForDisplay(route, failure, project, {diagnostics = [], debugOptions = {}} = {}) {
  if (!route && !failure) return null;
  const previewRoute = route || {};
  return {
    previewPoints: (previewRoute.points || []).map(project),
    segmentBreaks: [],
    hasRoute: !!route,
    waypoints: [],
    blindWalks: [],
    diagnostics,
    debugOptions,
    showPlannedPath: debugOptions.planned !== false,
    walkSegments: (previewRoute.walk_segments || []).map((segment) => segment.map(project)),
    ziplineSegments: (previewRoute.zipline_segments || [])
      .filter((segment) => Array.isArray(segment?.from) && Array.isArray(segment?.to))
      .map((segment) => ({
        ...segment,
        from: project(segment.from),
        to: project(segment.to),
        mount_spots: Array.isArray(segment.mount_spots) ? segment.mount_spots.filter(Array.isArray).map(project) : [],
      })),
    ropeSegments: (previewRoute.rope_segments || [])
      .filter((segment) => Array.isArray(segment?.from) && Array.isArray(segment?.to))
      .map((segment) => ({...segment, from: project(segment.from), to: project(segment.to)})),
    boatSegments: (previewRoute.boat_segments || [])
      .filter((segment) => Array.isArray(segment?.from) && Array.isArray(segment?.to))
      .map((segment) => ({...segment, from: project(segment.from), to: project(segment.to)})),
    lifterSegments: (previewRoute.lifter_segments || [])
      .filter((segment) => Array.isArray(segment?.from) && Array.isArray(segment?.to))
      .map((segment) => ({
        ...segment,
        from: project(segment.from),
        to: project(segment.to),
        door_path: (segment.door_path || []).filter(Array.isArray).map(project),
        board_anchor: Array.isArray(segment.board_anchor) ? project(segment.board_anchor) : null,
      })),
    jumpPadSegments: (previewRoute.jump_pad_segments || [])
      .filter((segment) => Array.isArray(segment?.from) && Array.isArray(segment?.to))
      .map((segment) => ({...segment, from: project(segment.from), to: project(segment.to)})),
    moveJumpSegments: (previewRoute.move_jump_segments || [])
      .filter((segment) => Array.isArray(segment?.from) && Array.isArray(segment?.to))
      .map((segment) => ({...segment, from: project(segment.from), to: project(segment.to)})),
    lotusHops: (previewRoute.lotus_segments || []).flatMap(({pads}) =>
      pads.slice(1).map((pad, index) => ({from: project(pads[index].center), to: project(pad.center)})),
    ),
    failure: failure
      ? {
          ...failure,
          segment_start: failure.segment_start ? project(failure.segment_start) : null,
          segment_goal: failure.segment_goal ? project(failure.segment_goal) : null,
          gap_start: failure.gap_start ? project(failure.gap_start) : null,
          gap_goal: failure.gap_goal ? project(failure.gap_goal) : null,
        }
      : null,
  };
}
