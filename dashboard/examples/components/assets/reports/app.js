document.addEventListener("alpine:init", () => {
  Alpine.data("examplePanel", () => ({ open: false, toggle() { this.open = !this.open } }));
});
