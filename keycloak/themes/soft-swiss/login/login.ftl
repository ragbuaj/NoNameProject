<#import "template.ftl" as layout>
<@layout.registrationLayout
    displayMessage=!messagesPerField.existsError('username','password')
    displayInfo=realm.password && realm.registrationAllowed && !registrationDisabled??; section>
    <#if section = "header">
        ${msg("loginAccountTitle")}
    <#elseif section = "form">
        <div id="kc-form">
            <div id="kc-form-wrapper">
                <#if realm.password>
                    <p class="ss-subtitle">${msg("loginAccountSubtitle")}</p>

                    <form id="kc-form-login" class="ss-form" action="${url.loginAction}" method="post">
                        <#if !usernameHidden??>
                            <div class="ss-field">
                                <label for="username" class="ss-label">
                                    <#if !realm.loginWithEmailAllowed>
                                        ${msg("username")}
                                    <#elseif !realm.registrationEmailAsUsername>
                                        ${msg("usernameOrEmail")}
                                    <#else>
                                        ${msg("email")}
                                    </#if>
                                </label>
                                <input
                                    tabindex="2"
                                    id="username"
                                    class="ss-input<#if messagesPerField.existsError('username','password')> is-invalid</#if>"
                                    name="username"
                                    value="${(login.username!'')}"
                                    type="text"
                                    autofocus
                                    autocomplete="username"
                                    aria-invalid="<#if messagesPerField.existsError('username','password')>true<#else>false</#if>"
                                    <#if messagesPerField.existsError('username','password')>aria-describedby="input-error"</#if>
                                    dir="ltr"
                                />
                                <#if messagesPerField.existsError('username','password')>
                                    <span id="input-error" class="ss-field-error" role="alert" aria-live="polite">
                                        ${kcSanitize(messagesPerField.getFirstError('username','password'))?no_esc}
                                    </span>
                                </#if>
                            </div>
                        </#if>

                        <div class="ss-field">
                            <div class="ss-label-row">
                                <label for="password" class="ss-label">${msg("password")}</label>
                                <#if realm.resetPasswordAllowed>
                                    <a tabindex="6" href="${url.loginResetCredentialsUrl}" class="ss-link ss-link-sm">
                                        ${msg("doForgotPassword")}
                                    </a>
                                </#if>
                            </div>

                            <div class="ss-password-wrap">
                                <input
                                    tabindex="3"
                                    id="password"
                                    class="ss-input ss-input-password<#if messagesPerField.existsError('username','password')> is-invalid</#if>"
                                    name="password"
                                    type="password"
                                    autocomplete="current-password"
                                    aria-invalid="<#if messagesPerField.existsError('username','password')>true<#else>false</#if>"
                                    <#if usernameHidden?? && messagesPerField.existsError('username','password')>aria-describedby="input-error"</#if>
                                />
                                <button
                                    type="button"
                                    class="ss-password-toggle"
                                    data-password-toggle="password"
                                    data-label-show="${msg("showPassword")}"
                                    data-label-hide="${msg("hidePassword")}"
                                    aria-label="${msg("showPassword")}"
                                    aria-controls="password"
                                    aria-pressed="false"
                                >
                                    <svg class="ss-eye-icon ss-eye-open" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                        <path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"/>
                                        <circle cx="12" cy="12" r="3"/>
                                    </svg>
                                    <svg class="ss-eye-icon ss-eye-closed" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                                        <path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"/>
                                        <path d="M14.084 14.158a3 3 0 0 1-4.242-4.242"/>
                                        <path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"/>
                                        <path d="m2 2 20 20"/>
                                    </svg>
                                </button>
                            </div>

                            <#if usernameHidden?? && messagesPerField.existsError('username','password')>
                                <span id="input-error" class="ss-field-error" role="alert" aria-live="polite">
                                    ${kcSanitize(messagesPerField.getFirstError('username','password'))?no_esc}
                                </span>
                            </#if>
                        </div>

                        <#if realm.rememberMe && !usernameHidden??>
                            <div id="kc-form-options" class="ss-options">
                                <label class="ss-checkbox-label" for="rememberMe">
                                    <input
                                        tabindex="5"
                                        id="rememberMe"
                                        name="rememberMe"
                                        type="checkbox"
                                        class="ss-checkbox"
                                        <#if login.rememberMe??>checked</#if>
                                    />
                                    <span>${msg("rememberMe")}</span>
                                </label>
                            </div>
                        </#if>

                        <div id="kc-form-buttons" class="ss-actions">
                            <input
                                type="hidden"
                                id="id-hidden-input"
                                name="credentialId"
                                <#if auth.selectedCredential?has_content>value="${auth.selectedCredential}"</#if>
                            />
                            <button
                                tabindex="7"
                                class="ss-btn ss-btn-primary ss-btn-block"
                                name="login"
                                id="kc-login"
                                type="submit"
                            >
                                ${msg("doLogIn")}
                            </button>
                        </div>
                    </form>
                </#if>
            </div>
        </div>
    <#elseif section = "info">
        <#if realm.password && realm.registrationAllowed && !registrationDisabled??>
            <div id="kc-registration-container" class="ss-registration">
                <span>
                    ${msg("noAccount")}
                    <a tabindex="8" href="${url.registrationUrl}" class="ss-link">
                        ${msg("doRegister")}
                    </a>
                </span>
            </div>
        </#if>
    <#elseif section = "socialProviders">
        <#if realm.password && social?? && social.providers?has_content>
            <div id="kc-social-providers" class="ss-social">
                <div class="ss-divider">
                    <span>${msg("identity-provider-login-label")}</span>
                </div>
                <ul class="ss-social-list">
                    <#list social.providers as p>
                        <li>
                            <a id="social-${p.alias}" class="ss-btn ss-btn-secondary ss-btn-block" href="${p.loginUrl}">
                                <span>${p.displayName!}</span>
                            </a>
                        </li>
                    </#list>
                </ul>
            </div>
        </#if>
    </#if>
</@layout.registrationLayout>
