import htmx from "htmx.org";
import Alpine from "alpinejs";
import focus from "@alpinejs/focus";

Alpine.plugin(focus);
window.htmx = htmx;
window.Alpine = Alpine;
Alpine.start();
