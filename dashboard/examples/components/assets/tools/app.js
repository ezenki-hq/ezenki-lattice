document.addEventListener("click", (event) => {
  const target = event.target;
  if (!(target instanceof Element)) return;
  if (target.closest("#example-dialog-open")) {
    document.getElementById("example-dialog")?.showModal();
  }
  if (target.closest("#example-dialog-close")) {
    document.getElementById("example-dialog")?.close();
  }
});
