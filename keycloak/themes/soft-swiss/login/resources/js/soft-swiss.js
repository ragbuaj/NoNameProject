(function () {
    document.addEventListener('DOMContentLoaded', function () {
        var form = document.getElementById('kc-form-login');
        if (form) {
            form.addEventListener('submit', function () {
                var submitBtn = document.getElementById('kc-login');
                if (submitBtn) {
                    submitBtn.disabled = true;
                }
            });
        }

        var toggles = document.querySelectorAll('[data-password-toggle]');
        toggles.forEach(function (button) {
            button.addEventListener('click', function () {
                var targetId = button.getAttribute('data-password-toggle');
                var input = targetId ? document.getElementById(targetId) : null;
                if (!input) return;

                var isHidden = input.type === 'password';
                input.type = isHidden ? 'text' : 'password';
                button.setAttribute('aria-pressed', isHidden ? 'true' : 'false');
                var nextLabel = isHidden
                    ? button.getAttribute('data-label-hide')
                    : button.getAttribute('data-label-show');
                if (nextLabel) {
                    button.setAttribute('aria-label', nextLabel);
                }
            });
        });
    });
})();
