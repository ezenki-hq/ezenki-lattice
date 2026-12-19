window.htmx.config.refreshOnHistoryMiss = true;
window.Alpine.data("dashboardShell", () => ({
  sidebarOpen: false,
  openSidebar() {
    this.sidebarOpen = true;
    document.getElementById("dashboard-sidebar")?.classList.add("open");
    this.$nextTick(() => document.querySelector("#dashboard-sidebar .brand")?.focus());
  },
  closeSidebar() {
    this.sidebarOpen = false;
    document.getElementById("dashboard-sidebar")?.classList.remove("open");
    this.$nextTick(() => document.querySelector(".mobile-menu")?.focus());
  },
}));
window.Alpine.data("dashboardDialog", () => ({
  close() { this.$el.closest("dialog")?.close(); },
}));
window.Alpine.data("dashboardDropdown", () => ({ open: false }));
window.Alpine.start();

document.addEventListener("htmx:configRequest", (event) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content;
  if (token) event.detail.headers["X-CSRF-Token"] = token;
});
document.addEventListener("htmx:beforeSwap", (event) => {
  if ([400, 401, 403, 404, 405, 409, 422, 500, 503].includes(event.detail.xhr?.status)) event.detail.shouldSwap = true;
});
document.addEventListener("htmx:afterSwap", (event) => {
  if (event.detail.target?.id !== "dashboard-workspace") return;
  const title = document.querySelector("title")?.textContent;
  if (title) document.title = title;
  window.Alpine.$data(document.body)?.closeSidebar();
});
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape") window.Alpine.$data(document.body)?.closeSidebar();
});
