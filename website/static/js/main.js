(function () {
  const API =
    window.SOCIALTRADER_API ||
    `${location.protocol}//${location.hostname}${location.port === "1313" ? ":8080" : location.port ? ":" + location.port : ""}`;

  function setAppLinks() {
    const app = window.SOCIALTRADER_APP || API.replace(/\/$/, "") || "http://127.0.0.1:8080";
    ["appLink", "ctaTrade", "ctaFinal"].forEach((id) => {
      const el = document.getElementById(id);
      if (el) el.href = app;
    });
  }

  function setupNav() {
    const toggle = document.getElementById("navToggle");
    const mobile = document.getElementById("navMobile");
    if (!toggle || !mobile) return;
    toggle.addEventListener("click", () => {
      const open = !mobile.hasAttribute("hidden");
      if (open) mobile.setAttribute("hidden", "");
      else mobile.removeAttribute("hidden");
    });
  }

  async function loadLive() {
    const statChain = document.getElementById("statChain");
    const statMarkets = document.getElementById("statMarkets");
    const table = document.getElementById("marketTable");
    const liveBook = document.getElementById("liveBook");
    if (!statChain && !table && !liveBook) return;

    try {
      const status = await fetch(`${API}/v1/system/status`).then((r) => r.json());
      const markets = await fetch(`${API}/v1/markets`).then((r) => r.json());
      if (statChain) statChain.textContent = status.chain_id ?? "—";
      const list = markets.markets || [];
      if (statMarkets) statMarkets.textContent = String(list.length);

      if (table) {
        list.forEach((m) => {
          const row = document.createElement("div");
          row.className = "m-row";
          row.innerHTML = `<span>${m.symbol || m.id}</span><span>${m.id}</span><span>${m.taker_fee_bps ?? 10} bps</span><span class="tag-live">${m.active === false ? "off" : "live"}</span>`;
          table.appendChild(row);
        });
        if (!list.length) {
          const row = document.createElement("div");
          row.className = "m-row";
          row.innerHTML = "<span>No markets — start API + deploy</span>";
          table.appendChild(row);
        }
      }

      if (liveBook) {
        let bookText = "Markets loaded.\n";
        if (list[0]) {
          const id = list[0].id || "S_USDC";
          try {
            const book = await fetch(`${API}/v1/markets/${id}/book`).then((r) => r.json());
            bookText += `\n${id} top of book\n`;
            bookText += `last: ${book.last_trade_price || "—"}\n`;
            bookText += `best bid: ${book.best_bid || "—"}\n`;
            bookText += `best ask: ${book.best_ask || "—"}\n`;
            (book.bids || []).slice(0, 3).forEach((b) => {
              bookText += `  bid ${b.price} x ${b.size}\n`;
            });
            (book.asks || []).slice(0, 3).forEach((a) => {
              bookText += `  ask ${a.price} x ${a.size}\n`;
            });
          } catch (e) {
            bookText += `\n(book fetch failed: ${e.message})`;
          }
        }
        bookText += `\n\nGET ${API}/v1/agent\n→ AI discovery + order tools`;
        liveBook.textContent = bookText;
      }
    } catch (e) {
      if (liveBook) {
        liveBook.textContent = `API offline at ${API}\n\nStart API, then refresh.\nbash scripts/e2e-revenue.sh`;
      }
      if (statChain) statChain.textContent = "offline";
      if (statMarkets) statMarkets.textContent = "0";
    }
  }

  setAppLinks();
  setupNav();
  loadLive();
})();
