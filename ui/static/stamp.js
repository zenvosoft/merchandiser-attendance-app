// Reads the position once, when the person presses the button to check in or
// out. There is no other place in this application that asks for a position.
(function () {
  "use strict";
  var form = document.querySelector("form[data-stamp]");
  if (!form) return;
  var button = form.querySelector('button[type="submit"]');
  var status = document.getElementById("status");
  var why = form.querySelector('[name="why"]');
  var without = form.querySelector('input[type="checkbox"][name="without"]');
  var label = button.textContent;

  function say(text) { status.textContent = text; status.hidden = text === ""; }

  function send(p) {
    ["lat", "lon", "acc"].forEach(function (k) { form.querySelector('input[name="' + k + '"]').value = p ? p[k] : ""; });
    form.submit();
  }

  function failed(text) {
    button.disabled = false;
    button.textContent = label;
    if (why.value.trim() !== "") return send(null);
    say(text + " You can write a reason and press the button again.");
    form.querySelector("details").open = true;
    why.focus();
  }

  form.addEventListener("submit", function (e) {
    e.preventDefault();
    if (without.checked) return send(null);
    if (!window.isSecureContext || !navigator.geolocation) {
      return failed("This browser gives a position only to a page with HTTPS.");
    }
    button.disabled = true;
    button.textContent = "Reading the position once…";
    say("");
    navigator.geolocation.getCurrentPosition(function (p) {
      send({ lat: p.coords.latitude, lon: p.coords.longitude, acc: p.coords.accuracy });
    }, function (err) {
      failed(err.code === 1 ? "The browser does not allow the position for this page." : "The phone did not find its position.");
    }, { enableHighAccuracy: true, timeout: 20000, maximumAge: 0 });
  });
})();
