// An image that loads fades in (`data-ready="true"`). One already complete when the action is attached
// (drawn again from the memory cache: a card recycled onto a cover seen before) shows at once
// (`data-ready="cached"`): a fade there replays an animation for a picture that was never missing.
export function revealImage(node: HTMLImageElement) {
  const reveal = () => {
    if (node.naturalWidth > 0 && !node.dataset.ready) node.dataset.ready = 'true';
  };
  node.addEventListener('load', reveal);
  if (node.complete && node.naturalWidth > 0) node.dataset.ready = 'cached';
  return {
    destroy() {
      node.removeEventListener('load', reveal);
    },
  };
}
