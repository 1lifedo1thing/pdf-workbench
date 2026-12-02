(() => {
  const storageKey = "pdf-workbench-theme";
  const root = document.documentElement;
  const themes = new Set(["light", "dark", "system"]);
  const validTheme = (value) => themes.has(value) ? value : "system";

  function savedTheme() {
    try {
      return validTheme(localStorage.getItem(storageKey));
    } catch {
      return "system";
    }
  }

  root.dataset.theme = savedTheme();

  document.addEventListener("DOMContentLoaded", () => {
    const control = document.querySelector(".theme-control");
    if (!control) return;

    const summary = control.querySelector("summary");
    const choices = control.querySelectorAll("[data-theme-choice]");
    function select(theme) {
      root.dataset.theme = theme;
      for (const choice of choices) {
        choice.setAttribute("aria-pressed", String(choice.dataset.themeChoice === theme));
      }
    }

    select(root.dataset.theme);
    control.hidden = false;
    for (const choice of choices) {
      choice.addEventListener("click", () => {
        const theme = choice.dataset.themeChoice;
        select(theme);
        try {
          localStorage.setItem(storageKey, theme);
        } catch {
          // The current page can still switch themes without storage.
        }
        control.open = false;
        summary.focus();
      });
    }

    control.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && control.open) {
        event.preventDefault();
        control.open = false;
        summary.focus();
      }
    });

    document.addEventListener("pointerdown", (event) => {
      if (control.open && !control.contains(event.target)) control.open = false;
    });

    window.addEventListener("storage", (event) => {
      if (event.key === storageKey || event.key === null) select(savedTheme());
    });
  });
})();
