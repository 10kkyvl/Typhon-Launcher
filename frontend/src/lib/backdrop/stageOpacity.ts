/** How far the page scrolls before the stage is gone: before the grid under the header covers it. */
const STAGE_GONE_PX = 220;

export function stageOpacity(scrollTop: number): number {
  const y = Number.isFinite(scrollTop) && scrollTop > 0 ? scrollTop : 0;
  return Math.max(0, 1 - y / STAGE_GONE_PX);
}
