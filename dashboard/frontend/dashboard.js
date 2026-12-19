document.addEventListener("htmx:configRequest", (event) => {
  const token = document.querySelector('meta[name="csrf-token"]')?.content;
  if (token) event.detail.headers["X-CSRF-Token"] = token;
});

document.addEventListener("htmx:afterSwap", (event) => {
  if (event.detail.target?.id !== "dashboard-workspace") return;
  const title = event.detail.target.querySelector("[data-page-title]")?.dataset.pageTitle;
  if (title) document.title = title;
});
