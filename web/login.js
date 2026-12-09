/* Вход: показать ошибку и очистить поле пароля. Вынесено из login.html,
   чтобы страница не требовала inline-скриптов (CSP script-src 'self'). */
(function () {
  'use strict';
  if (!new URLSearchParams(location.search).has('error')) { return; }
  var el = document.getElementById('login-error');
  if (el) { el.hidden = false; }
  var input = document.querySelector('input[name="password"]');
  if (input) { input.value = ''; input.focus(); }
})();
