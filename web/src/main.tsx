// The stylesheets come first and in one place, in the order of the cascade: a rule of a page wins over the kit
// (ui.css) at equal specificity. Pages must not import them again, or the order depends on who imports first.
// code-hub.css is the exception: only the /code surface uses it, and it is loaded with that page.
import "./styles/tokens.css";
import "./styles/app.css";
import "./styles/shell.css";
import "./styles/auth.css";
import "./ui/ui.css";
import "./ui/code/code.css";
import "./styles/work.css";
import "./styles/actions.css";
import "./styles/todo.css";
import "./styles/admin.css";
import "./styles/connectors.css";
import { QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { queryClient } from "./api/queryClient.ts";
import { currentLocale } from "./i18n/locale.ts";
import { loadMessages } from "./i18n/useT.ts";
import { releaseChanged } from "./lib/lazyPage.tsx";
import { router } from "./router.tsx";
import { initCspNonce } from "./ui/nonce.ts";
import { initPrefs } from "./ui/shell/prefs.ts";

initCspNonce();
initPrefs();
document.documentElement.lang = currentLocale();

// The messages of one language and the script of the first page load side by side, before the first render: a
// Suspense fallback would stay on screen for about 300 ms even with everything in the cache.
try {
  await Promise.all([loadMessages(), router.load()]);
  createRoot(document.getElementById("root")!).render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </StrictMode>,
  );
} catch (err) {
  // The messages are missing too: this text cannot come from them.
  console.error(err);
  if (await releaseChanged()) window.location.reload();
  else document.getElementById("root")!.textContent = currentLocale() === "it" ? "La pagina non si è caricata. Ricaricala." : "The page did not load. Reload it.";
}
