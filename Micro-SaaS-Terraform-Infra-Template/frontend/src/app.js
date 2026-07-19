const endpoint = window.APP_CONFIG.apiEndpoint;
const status = document.querySelector("#status");
const results = document.querySelector("#results");
const progress = document.querySelector("#progress");
const progressTitle = document.querySelector("#progress-title");
const progressDetail = document.querySelector("#progress-detail");
const form = document.querySelector("#lease-form");
const fileInput = document.querySelector("#lease-file");
const button = document.querySelector("#analyze-button");

async function request(path, options) {
  const response = await fetch(`${endpoint}${path}`, options);
  const body = response.status === 204 ? null : await response.json();
  if (!response.ok) {
    throw new Error(body.error || `Request failed (${response.status})`);
  }
  return body;
}

function authHeaders(accessToken, extra = {}) {
  return { "x-lease-token": accessToken, ...extra };
}

async function pollLease(leaseId, accessToken) {
  for (let attempt = 0; attempt < 60; attempt += 1) {
    const lease = await request(`/leases/${encodeURIComponent(leaseId)}`, {
      headers: authHeaders(accessToken),
    });
    if (lease.status === "SUCCEEDED") return lease;
    if (lease.status === "FAILED" && attempt > 3) {
      throw new Error(lease.error || "Analysis failed. Please try again.");
    }
    progressTitle.textContent =
      lease.status === "PROCESSING" ? "Reading every clause…" : "Waiting for analysis…";
    progressDetail.textContent =
      lease.status === "PROCESSING"
        ? "Checking fees, responsibilities, deadlines, and negotiation points."
        : "Your analysis is securely queued.";
    await new Promise((resolve) => setTimeout(resolve, 3000));
  }
  throw new Error("Analysis is taking longer than expected. Refresh and try again.");
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const file = fileInput.files[0];
  if (!file || file.size > 4_500_000) {
    showError("Choose a PDF or text file smaller than 4.5 MB.");
    return;
  }
  const contentType =
    file.type === "text/plain" || file.name.toLowerCase().endsWith(".txt")
      ? "text/plain"
      : "application/pdf";
  setBusy(true, "Preparing private upload…", "No document content passes through the browser app.");
  try {
    const upload = await request("/leases/uploads", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        filename: file.name,
        contentType,
        state: new FormData(form).get("state"),
      }),
    });
    sessionStorage.setItem("leaselens:last", JSON.stringify({
      leaseId: upload.leaseId,
      accessToken: upload.accessToken,
    }));
    progressTitle.textContent = "Uploading securely…";
    await uploadDocument(upload.uploadUrl, file, contentType);
    progressTitle.textContent = "Starting analysis…";
    await request(`/leases/${encodeURIComponent(upload.leaseId)}/analysis`, {
      method: "POST",
      headers: authHeaders(upload.accessToken),
    });
    const lease = await pollLease(upload.leaseId, upload.accessToken);
    renderAnalysis(lease, upload.accessToken);
  } catch (error) {
    showError(error.message);
  } finally {
    button.disabled = false;
  }
});

async function uploadDocument(url, file, contentType) {
  const response = await fetch(url, {
    method: "PUT",
    headers: { "content-type": contentType },
    body: file,
  });
  if (!response.ok) throw new Error("The secure upload failed. Please try again.");
}

function setBusy(isBusy, title, detail) {
  button.disabled = isBusy;
  results.classList.add("hidden");
  progress.classList.toggle("hidden", !isBusy);
  progress.classList.remove("error");
  progressTitle.textContent = title;
  progressDetail.textContent = detail;
}

function showError(message) {
  progress.classList.remove("hidden");
  progress.classList.add("error");
  progressTitle.textContent = "We couldn't complete the analysis";
  progressDetail.textContent = message;
  button.disabled = false;
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function findingCard(item) {
  const card = el("article", "finding");
  const top = el("div", "finding-title");
  top.append(el("h4", "", item.title || item.name || "Finding"));
  if (item.severity) top.append(el("span", `risk ${item.severity.toLowerCase()}`, item.severity));
  card.append(top, el("p", "", item.explanation || item.trigger || ""));
  if (item.amount) card.append(el("p", "amount", item.amount));
  if (item.quote || item.clause) card.append(el("blockquote", "", item.quote || item.clause));
  return card;
}

function section(title, items, renderer = findingCard) {
  if (!items?.length) return null;
  const wrapper = el("section", "analysis-section");
  wrapper.append(el("h3", "", title));
  const list = el("div", "finding-list");
  items.forEach((item) => list.append(renderer(item)));
  wrapper.append(list);
  return wrapper;
}

function renderAnalysis(lease, accessToken) {
  progress.classList.add("hidden");
  results.replaceChildren();
  results.classList.remove("hidden");
  const analysis = lease.result;
  const summary = el("div", "summary-card");
  const riskLevel = analysis.overallRisk || "MEDIUM";
  summary.append(
    el("span", `risk ${riskLevel.toLowerCase()}`, `${riskLevel} RISK`),
    el("h2", "", "Your lease, decoded"),
    el("p", "", analysis.summary),
  );
  results.append(summary);

  [
    section("Red flags", analysis.redFlags),
    section("Unusual clauses", analysis.unusualClauses),
    section("Money traps", analysis.moneyTraps),
    section("Your renter rights", analysis.renterRights),
    section("Negotiation points", analysis.negotiationPoints, (item) => {
      const card = findingCard({ title: item.clause, explanation: item.why });
      card.append(el("p", "suggestion", `Try: “${item.suggestedLanguage}”`));
      return card;
    }),
    section("Move-out checklist", analysis.moveOutChecklist, (item) =>
      el("div", "check-item", `✓ ${item}`),
    ),
  ].filter(Boolean).forEach((node) => results.append(node));

  results.append(el("p", "disclaimer", analysis.disclaimer));
  const remove = el("button", "delete-button", "Delete this analysis");
  remove.type = "button";
  remove.addEventListener("click", async () => {
    remove.disabled = true;
    try {
      await request(`/leases/${encodeURIComponent(lease.leaseId)}`, {
        method: "DELETE",
        headers: authHeaders(accessToken),
      });
      sessionStorage.removeItem("leaselens:last");
      results.replaceChildren(el("p", "deleted", "Analysis deleted."));
    } catch (error) {
      remove.textContent = error.message;
      remove.disabled = false;
    }
  });
  results.append(remove);
  results.scrollIntoView({ behavior: "smooth" });
}

request("/health")
  .then(() => {
    status.textContent = "Service ready";
    status.classList.add("ready");
  })
  .catch((error) => {
    status.textContent = `Service unavailable: ${error.message}`;
    status.classList.add("offline");
  });
