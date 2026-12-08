<#macro registrationLayout bodyClass="" displayInfo=false displayMessage=true displayRequiredFields=false>
<!DOCTYPE html>
<html class="${properties.kcHtmlClass!}" lang="${(locale.currentLanguageTag)!'id'}"<#if (locale.rtl)?has_content && locale.rtl> dir="rtl"</#if>>

<head>
    <meta charset="utf-8" />
    <meta http-equiv="Content-Type" content="text/html; charset=UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0, viewport-fit=cover" />
    <meta name="robots" content="noindex, nofollow" />
    <meta name="theme-color" content="#2946D6" />

    <#if properties.meta?has_content>
        <#list properties.meta?split(' ') as meta>
            <meta name="${meta?split('==')[0]}" content="${meta?split('==')[1]}" />
        </#list>
    </#if>

    <title>${msg("loginTitle",(realm.displayName!''))}</title>

    <link rel="preconnect" href="https://fonts.googleapis.com" />
    <link rel="preconnect" href="https://fonts.gstatic.com" crossorigin />
    <link
        rel="stylesheet"
        href="https://fonts.googleapis.com/css2?family=Work+Sans:wght@400;500;600;700&display=swap"
    />

    <#if properties.stylesCommon?has_content>
        <#list properties.stylesCommon?split(' ') as style>
            <link href="${url.resourcesCommonPath}/${style}" rel="stylesheet" />
        </#list>
    </#if>
    <#if properties.styles?has_content>
        <#list properties.styles?split(' ') as style>
            <link href="${url.resourcesPath}/${style}" rel="stylesheet" />
        </#list>
    </#if>
    <#if properties.scripts?has_content>
        <#list properties.scripts?split(' ') as script>
            <script src="${url.resourcesPath}/${script}" defer></script>
        </#list>
    </#if>
    <#if scripts??>
        <#list scripts as script>
            <script src="${script}" type="text/javascript"></script>
        </#list>
    </#if>
</head>

<body class="${properties.kcBodyClass!} ${bodyClass}">
    <div class="ss-shell">
        <main class="ss-card" aria-labelledby="kc-page-title">
            <header class="ss-header">
                <div class="ss-brand-row">
                    <div class="ss-brand">
                        <div class="ss-brand-mark" aria-hidden="true">N</div>
                        <div class="ss-brand-text">
                            <span class="ss-brand-name">${msg("appBrandName")}</span>
                            <span class="ss-brand-subtitle">${msg("appBrandSubtitle")}</span>
                        </div>
                    </div>

                    <#if realm.internationalizationEnabled && locale.supported?size gt 1>
                        <nav class="ss-locale" aria-label="Language">
                            <#list locale.supported as l>
                                <#assign isCurrentLocale = (l.languageTag?? && locale.currentLanguageTag?? && l.languageTag == locale.currentLanguageTag) || (l.label == locale.current)>
                                <a
                                    href="${l.url}"
                                    class="ss-locale-link<#if isCurrentLocale> is-active</#if>"
                                    <#if isCurrentLocale>aria-current="true"</#if>
                                    lang="${l.languageTag!}"
                                >${(l.languageTag!l.label)?upper_case}</a>
                            </#list>
                        </nav>
                    </#if>
                </div>

                <div class="ss-heading-group">
                    <#if !(auth?has_content && auth.showUsername() && !auth.showResetCredentials())>
                        <h1 id="kc-page-title" class="ss-title"><#nested "header"></h1>
                        <#if displayRequiredFields>
                            <p class="ss-required-note">
                                <span class="ss-required-star">*</span> ${msg("requiredFields")}
                            </p>
                        </#if>
                    <#else>
                        <h1 id="kc-page-title" class="ss-title"><#nested "header"></h1>
                        <div id="kc-username" class="ss-attempted-user">
                            <span id="kc-attempted-username" class="ss-attempted-name">${auth.attemptedUsername}</span>
                            <a id="reset-login" class="ss-link" href="${url.loginRestartFlowUrl}" aria-label="${msg("restartLoginTooltip")}">
                                ${msg("restartLoginTooltip")}
                            </a>
                        </div>
                    </#if>
                </div>
            </header>

            <div class="ss-content">
                <#if displayMessage && message?has_content && (message.type != 'warning' || !isAppInitiatedAction??)>
                    <div class="ss-alert ss-alert-${message.type}" role="<#if message.type == 'error'>alert<#else>status</#if>">
                        <span class="ss-alert-dot" aria-hidden="true"></span>
                        <span class="ss-alert-text">${kcSanitize(message.summary)?no_esc}</span>
                    </div>
                </#if>

                <#nested "form">

                <#if auth?has_content && auth.showTryAnotherWayLink()>
                    <form id="kc-select-try-another-way-form" action="${url.loginAction}" method="post" class="ss-try-another-way">
                        <input type="hidden" name="tryAnotherWay" value="on" />
                        <button type="submit" id="try-another-way" class="ss-link-button">
                            ${msg("doTryAnotherWay")}
                        </button>
                    </form>
                </#if>

                <#nested "socialProviders">

                <#if displayInfo>
                    <div id="kc-info" class="ss-info">
                        <#nested "info">
                    </div>
                </#if>
            </div>
        </main>
    </div>
</body>
</html>
</#macro>
