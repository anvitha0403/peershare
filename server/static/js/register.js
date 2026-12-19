document.getElementById("registerForm").addEventListener("submit", async function (e) {
  e.preventDefault();

  const username = document.getElementById("username").value.trim();
  const password = document.getElementById("password").value;
  const confirmPassword = document.getElementById("confirmPassword").value;
  const message = document.getElementById("message");
  const submitBtn = document.getElementById("submitBtn");

  if (password !== confirmPassword) {
    showMessage("Passwords do not match", "error");
    return;
  }

  submitBtn.disabled = true;
  try {
    const response = await fetch("/api/register", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username: username, password: password })
    });

    if (response.ok) {
      showMessage("Account created. Redirecting to sign in...", "success");
      setTimeout(() => { window.location.href = "/login"; }, 1000);
      return;
    }

    let errorMessage = "Could not create account";
    try {
      const data = await response.json();
      errorMessage = data.error || errorMessage;
    } catch (parseError) {
      errorMessage = `Could not create account (${response.status})`;
    }
    showMessage(errorMessage, "error");
  } catch (err) {
    console.error("Register error:", err);
    showMessage("Error connecting to server. Please try again.", "error");
  } finally {
    submitBtn.disabled = false;
  }

  function showMessage(text, kind) {
    message.textContent = text;
    message.className = `message show ${kind}`;
  }
});
