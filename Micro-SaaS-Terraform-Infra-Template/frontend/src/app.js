const endpoint = window.APP_CONFIG.apiEndpoint;
const status = document.querySelector("#status");
const result = document.querySelector("#result");
const form = document.querySelector("#task-form");

async function request(path, options) {
  const response = await fetch(`${endpoint}${path}`, options);
  const body = await response.json();
  if (!response.ok) {
    throw new Error(body.error || `Request failed (${response.status})`);
  }
  return body;
}

async function pollTask(taskId) {
  for (let attempt = 0; attempt < 30; attempt += 1) {
    const { task } = await request(`/tasks/${encodeURIComponent(taskId)}`);
    result.textContent = JSON.stringify(task, null, 2);
    if (["SUCCEEDED", "FAILED"].includes(task.status)) {
      return;
    }
    await new Promise((resolve) => setTimeout(resolve, 2000));
  }
  throw new Error("Task did not complete in time");
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  result.textContent = "Queueing…";
  try {
    const task = await request("/tasks", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ message: new FormData(form).get("message") }),
    });
    await pollTask(task.taskId);
  } catch (error) {
    result.textContent = error.message;
  }
});

request("/health")
  .then(() => {
    status.textContent = "API is healthy";
  })
  .catch((error) => {
    status.textContent = `API unavailable: ${error.message}`;
  });
