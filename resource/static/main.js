function initFormSelect(select, settings) {
  if (select.is('select.dashboard-native-select')) {
    return select;
  }
  select.dropdown(settings);
  return select.closest('.ui.dropdown');
}

function setFormSelectValue(select, value) {
  if (select.is('select.dashboard-native-select')) {
    select.val(value).trigger('change');
  } else {
    select.dropdown('set selected', value);
  }
}

// CSRF 保护：从 Cookie 读取 CSRF token
function getCSRFToken() {
  var match = document.cookie.match(new RegExp('(^| )beacon-csrf=([^;]+)'));
  return match ? decodeURIComponent(match[2]) : '';
}

// 全局 AJAX 设置：自动为非安全方法附加 CSRF token
$.ajaxSetup({
  beforeSend: function(xhr, settings) {
    if (!/^(GET|HEAD|OPTIONS|TRACE)$/i.test(settings.type)) {
      var csrfToken = getCSRFToken();
      if (csrfToken) {
        xhr.setRequestHeader('X-CSRF-Token', csrfToken);
      }
    }
  }
});

let LANG = {
  Add: "添加",
  Edit: "修改",
  AlarmRule: "报警规则",
  Notification: "通知方式",
  Server: "服务器",
  Monitor: "监控",
  Cron: "计划任务",
}

function updateLang(newLang) {
  if (newLang) {
    LANG = newLang;
  }
}

function readableBytes(bytes) {
  if (!bytes) {
    return '0B'
  }
  var i = Math.floor(Math.log(bytes) / Math.log(1024)),
    sizes = ["B", "KB", "MB", "GB", "TB", "PB", "EB", "ZB", "YB"];
  return parseFloat((bytes / Math.pow(1024, i)).toFixed(2)) + sizes[i];
}

const confirmBtn = $(".mini.confirm.modal .beacon-primary-btn.button");

function showConfirm(title, content, callFn, extData) {
  const modal = $(".mini.confirm.modal");
  modal.children(".header").text(title);
  modal.children(".content").text(content);
  if (confirmBtn.hasClass("loading")) {
    return false;
  }
  modal
    .modal({
      closable: true,
      onApprove: function () {
        confirmBtn.toggleClass("loading");
        callFn(extData);
        return false;
      },
    })
    .modal("show");
}

function extractAjaxError(xhr, fallback) {
  if (xhr && xhr.responseJSON) {
    if (xhr.responseJSON.message) return xhr.responseJSON.message;
    if (xhr.responseJSON.error) return xhr.responseJSON.error;
  }
  if (xhr && typeof xhr.responseText === "string" && xhr.responseText) {
    try {
      var parsed = JSON.parse(xhr.responseText);
      if (parsed && parsed.message) return parsed.message;
      if (parsed && parsed.error) return parsed.error;
    } catch (e) {}
    return xhr.responseText;
  }
  if (xhr && xhr.message) {
    return xhr.message;
  }
  return fallback || (xhr && xhr.status ? "HTTP " + xhr.status : "Request failed");
}

function postJson(url, data) {
  return $.ajax({
    url: url,
    type: "POST",
    contentType: "application/json",
    data: JSON.stringify(data),
  }).done((resp) => {
    if (resp.code == 200) {
      if (resp.message) {
        alert(resp.message);
      } else {
        alert("Deleted successfully");
      }
      window.location.reload();
    } else {
      alert("Delete failed (" + resp.code + "): " + resp.message);
      confirmBtn.removeClass("loading");
    }
  })
    .fail((err) => {
      alert("Delete failed: " + extractAjaxError(err));
      confirmBtn.removeClass("loading");
    });
}

function showFormModal(modelSelector, formID, URL, getData, onSuccess, onVisible) {
  const $modal = $(modelSelector);
  $modal.data("modal-url", URL);
  $modal.data("modal-form-id", formID);
  $modal.data("modal-get-data", getData || null);
  $modal.data("modal-on-success", onSuccess || null);
  $modal.data("modal-on-visible", onVisible || null);

  // 初始化 modal 一次
  if (!$modal.data("modal-initialized")) {
    if ($modal.find(".modal-esc-deny").length === 0) {
      $modal.append(
        `<div class="actions" style="display:none">
           <button class="ui deny button modal-esc-deny"></button>
         </div>`
      );
    }

    $modal.modal({
      closable: false,
      detachable: true,
      observeChanges: true,
      keyboard: true,
      transition: "scale",
      duration: 300,
      autofocus: !$modal.hasClass("notification") && !$modal.hasClass("rule"),

      onShow: function () {
        $(document).on("keydown.modalEsc", function (e) {
          if ((e.key === "Escape" || e.keyCode === 27) && $modal.hasClass("active")) {
            $modal.find(".modal-esc-deny").trigger("click");
          }
        });

        // 点击遮罩严格关闭
        setTimeout(() => {
          const $dimmer = $modal.closest(".ui.dimmer");
          let mouseDownOnDimmer = false;

          $dimmer.off("mousedown.modalClickClose mouseup.modalClickClose");
          $dimmer.on("mousedown.modalClickClose", function (e) {
            if ($(e.target).hasClass("dimmer")) mouseDownOnDimmer = true;
          });
          $dimmer.on("mouseup.modalClickClose", function (e) {
            if (mouseDownOnDimmer && $(e.target).hasClass("dimmer")) {
              // 隐藏弹窗不能触发 deny，否则关闭完成回调不会执行。
              if ($modal.hasClass("active") && !$modal.hasClass("animating")) {
                $modal.find(".modal-esc-deny").trigger("click");
              }
            }
            mouseDownOnDimmer = false;
          });
        }, 0);
      },

      onHidden: function () {
        $(document).off("keydown.modalEsc");
        $modal.closest(".ui.dimmer").off("mousedown.modalClickClose mouseup.modalClickClose");
      },

      onVisible: function () {
        const visible = $modal.data("modal-on-visible");
        if (visible) visible();
      },

      onApprove: function () {
        let success = false;
        const btn = $(modelSelector + " .beacon-primary-btn.button");
        const form = $(modelSelector + " form");
        if (btn.hasClass("loading")) {
          return success;
        }
        form.children(".message").remove();
        btn.toggleClass("loading");
        const readForm = $modal.data("modal-get-data");
        const formSelector = $modal.data("modal-form-id");
        const data = readForm
          ? readForm()
          : $(formSelector)
            .serializeArray()
            .reduce(function (obj, item) {
              // ID 类的数据
              if (
                item.name.endsWith("_id") ||
                item.name === "id" ||
                item.name === "ID" ||
                item.name === "ServerID" ||
                item.name === "RequestType" ||
                item.name === "RequestMethod" ||
                item.name === "SMTPPort" ||
                item.name === "TriggerMode" ||
                item.name === "TaskType" ||
                item.name === "DisplayIndex" ||
                item.name === "Type" ||
                item.name === "Cover" ||
                item.name === "Duration" ||
                item.name === "MaxRetries" ||
                item.name === "Provider" ||
                item.name === "WebhookMethod" ||
                item.name === "WebhookRequestType"
              ) {
                obj[item.name] = parseInt(item.value);
              } else if (item.name.endsWith("Latency")) {
                obj[item.name] = parseFloat(item.value);
              } else if (item.name === "Command") {
                obj[item.name] = trimCommandTrailingBlankLines(item.value);
              } else {
                obj[item.name] = item.value;
              }

              if (item.name.endsWith("ServersRaw")) {
                if (item.value.length > 2) {
                  obj[item.name] = JSON.stringify(
                    [...item.value.matchAll(/\d+/gm)].map((k) =>
                      parseInt(k[0])
                    )
                  );
                }
              }

              if (item.name.endsWith("TasksRaw")) {
                if (item.value.length > 2) {
                  obj[item.name] = JSON.stringify(
                    [...item.value.matchAll(/\d+/gm)].map((k) =>
                      parseInt(k[0])
                    )
                  );
                }
              }

              if (item.name.endsWith("DDNSProfilesRaw")) {
                if (item.value.length > 2) {
                  obj[item.name] = JSON.stringify(
                    [...item.value.matchAll(/\d+/gm)].map((k) =>
                      parseInt(k[0])
                    )
                  );
                }
              }

              return obj;
            }, {});
        $.post($modal.data("modal-url"), JSON.stringify(data))
          .done(function (resp) {
            if (resp.code == 200) {
              const successCb = $modal.data("modal-on-success");
              if (successCb) {
                successCb(resp);
              } else {
                window.location.reload()
              }
            } else {
              form.append(
                $('<div class="ui negative message"><div class="header">Operation Failed</div></div>')
                  .append($("<p>").text(resp.message))
              );
            }
          })
          .fail(function (err) {
            form.append(
              $('<div class="ui negative message"><div class="header">Request Failed</div></div>')
                .append($("<p>").text(extractAjaxError(err)))
            );
          })
          .always(function () {
            btn.toggleClass("loading");
          });
        return success;
      },
    });

    $modal.data("modal-initialized", true);
  }

  // 防止动画中重复 show
  if (!$modal.hasClass("active") && !$modal.hasClass("animating")) {
    $modal.modal("show");
  }
}

function trimCommandTrailingBlankLines(command) {
  return command.replace(/[\t ]*(?:\r?\n)+$/g, "");
}

function alertRuleTypeChanged() {
  const type = parseInt($("#ruleForm [name=AlertType]").val(), 10) || 0;
  $(".standard-alert-fields").toggle(type === 0);
  $(".expiration-alert-fields").toggle(type === 1);
  $(".subscription-expiration-alert-fields").toggle(type === 2);
}

function alertRuleData() {
  const form = $("#ruleForm");
  const alertType = parseInt(form.find("[name=AlertType]").val(), 10) || 0;
  const data = {
    AlertType: alertType,
    ID: parseInt(form.find("[name=ID]").val(), 10) || 0,
    Name: form.find("[name=Name]").val().trim(),
    NotificationTag: form.find("[name=NotificationTag]").val().trim(),
  };
  if (alertType === 1) {
    const value = form.find("[name=SkipServersRaw]").val() || "";
    data.AdvanceDays = parseInt(form.find("[name=AdvanceDays]").val(), 10) || 0;
    data.DailyReminder = form.find("[name=DailyReminder]").is(":checked") ? "on" : "";
    data.Enable = form.find("[name=ExpirationEnable]").is(":checked") ? "on" : "";
    data.Cover = parseInt(form.find("[name=Cover]").val(), 10) || 0;
    data.SkipServersRaw = JSON.stringify(
      [...String(value).matchAll(/\d+/g)].map(function (match) {
        return parseInt(match[0], 10);
      })
    );
    return data;
  }
  if (alertType === 2) {
    const value = form.find("[name=SkipSubscriptionsRaw]").val() || "";
    data.AdvanceDays = parseInt(form.find("[name=SubscriptionAdvanceDays]").val(), 10) || 0;
    data.DailyReminder = form.find("[name=SubscriptionDailyReminder]").is(":checked") ? "on" : "";
    data.Enable = form.find("[name=SubscriptionExpirationEnable]").is(":checked") ? "on" : "";
    data.Cover = parseInt(form.find("[name=SubscriptionCover]").val(), 10) || 0;
    data.SkipSubscriptionsRaw = JSON.stringify(
      [...String(value).matchAll(/\d+/g)].map(function (match) {
        return parseInt(match[0], 10);
      })
    );
    return data;
  }
  data.RulesRaw = form.find("[name=RulesRaw]").val();
  data.TriggerMode = parseInt(form.find("[name=TriggerMode]").val(), 10) || 0;
  data.FailTriggerTasksRaw = JSON.stringify(
    [...String(form.find("[name=FailTriggerTasksRaw]").val() || "").matchAll(/\d+/g)]
      .map(function (match) { return parseInt(match[0], 10); })
  );
  data.RecoverTriggerTasksRaw = JSON.stringify(
    [...String(form.find("[name=RecoverTriggerTasksRaw]").val() || "").matchAll(/\d+/g)]
      .map(function (match) { return parseInt(match[0], 10); })
  );
  data.Enable = form.find("[name=Enable]").is(":checked") ? "on" : "";
  return data;
}

function addOrEditAlertRule(rule, alertType) {
  const modal = $(".rule.modal");
  const form = $("#ruleForm");
  const type = alertType || 0;
  modal.children(".header").text((rule ? LANG.Edit : LANG.Add) + ' ' + LANG.AlarmRule);
  modal.find(".beacon-primary-btn.button").html(
    rule ? LANG.Edit + '<i class="edit icon"></i>' : LANG.Add + '<i class="add icon"></i>'
  );
  const alertTypeSelect = form.find("select[name=AlertType]");
  setFormSelectValue(alertTypeSelect, String(type));
  const alertTypeDropdown = alertTypeSelect.closest(".ui.dropdown");
  alertTypeSelect.prop("disabled", false);
  alertTypeDropdown.removeClass("disabled");
  alertTypeDropdown.attr("aria-disabled", "false");
  form.find("[name=ID]").val(rule ? rule.ID : 0);
  form.find("[name=Name]").val(rule ? rule.Name : "");
  form.find("[name=NotificationTag]").val(rule ? rule.NotificationTag : "default");

  if (type === 0) {
    form.find("[name=RulesRaw]").val(rule ? rule.RulesRaw : "");
    setFormSelectValue(form.find("[name=TriggerMode]"), String(rule ? rule.TriggerMode : 0));
    modal.find(".ui.rule-enable.checkbox").checkbox(
      rule && rule.Enable ? "set checked" : "set unchecked"
    );
    form.find("[name=AdvanceDays]").val(1);
    setFormSelectValue(form.find("[name=Cover]"), "0");
    setSearchPickerValue(form, "SkipServersRaw", []);
    setSearchPickerValue(form, "SkipSubscriptionsRaw", []);
    modal.find(".expiration-daily-reminder").checkbox("set unchecked");
    modal.find(".expiration-rule-enable").checkbox(
      !rule || rule.Enable ? "set checked" : "set unchecked"
    );
    form.find("[name=SubscriptionAdvanceDays]").val(1);
    setFormSelectValue(form.find("[name=SubscriptionCover]"), "0");
    modal.find(".subscription-expiration-daily-reminder").checkbox("set unchecked");
    modal.find(".subscription-expiration-rule-enable").checkbox("set checked");
    setSearchPickerValue(form, "FailTriggerTasksRaw", rule ? rule.FailTriggerTasksRaw : []);
    setSearchPickerValue(form, "RecoverTriggerTasksRaw", rule ? rule.RecoverTriggerTasksRaw : []);
  } else if (type === 1) {
    form.find("[name=RulesRaw]").val("");
    setFormSelectValue(form.find("[name=TriggerMode]"), "0");
    setSearchPickerValue(form, "FailTriggerTasksRaw", []);
    setSearchPickerValue(form, "RecoverTriggerTasksRaw", []);
    setSearchPickerValue(form, "SkipSubscriptionsRaw", []);
    modal.find(".ui.rule-enable.checkbox").checkbox(
      rule && rule.Enable ? "set checked" : "set unchecked"
    );
    const expirationRule = rule ? JSON.parse(rule.RulesRaw || "[]")[0] || {} : {};
    form.find("[name=AdvanceDays]").val(rule ? expirationRule.advance_days : 1);
    setFormSelectValue(form.find("[name=Cover]"),
      String(rule ? expirationRule.cover || 0 : 0)
    );
    modal.find(".expiration-daily-reminder").checkbox(
      rule && expirationRule.daily_reminder ? "set checked" : "set unchecked"
    );
    modal.find(".expiration-rule-enable").checkbox(
      !rule || rule.Enable ? "set checked" : "set unchecked"
    );
    const serverIDs = Object.keys(expirationRule.ignore || {}).map(function (id) {
      return parseInt(id, 10);
    });
    setSearchPickerValue(form, "SkipServersRaw", serverIDs);
  } else {
    form.find("[name=RulesRaw]").val("");
    setFormSelectValue(form.find("[name=TriggerMode]"), "0");
    setSearchPickerValue(form, "FailTriggerTasksRaw", []);
    setSearchPickerValue(form, "RecoverTriggerTasksRaw", []);
    setSearchPickerValue(form, "SkipServersRaw", []);
    const expirationRule = rule ? JSON.parse(rule.RulesRaw || "[]")[0] || {} : {};
    form.find("[name=SubscriptionAdvanceDays]").val(rule ? expirationRule.advance_days : 1);
    setFormSelectValue(form.find("[name=SubscriptionCover]"),
      String(rule ? expirationRule.cover || 0 : 0)
    );
    modal.find(".subscription-expiration-daily-reminder").checkbox(
      rule && expirationRule.daily_reminder ? "set checked" : "set unchecked"
    );
    modal.find(".subscription-expiration-rule-enable").checkbox(
      !rule || rule.Enable ? "set checked" : "set unchecked"
    );
    const subscriptionIDs = Object.keys(expirationRule.ignore || {}).map(function (id) {
      return parseInt(id, 10);
    });
    setSearchPickerValue(form, "SkipSubscriptionsRaw", subscriptionIDs);
  }
  alertRuleTypeChanged();
  showFormModal(".rule.modal", "#ruleForm", "/api/alert-rule", alertRuleData);
}

function addOrEditNotification(notification) {
  const modal = $(".notification.modal");
  const current = notification || {};
  modal.children(".header").text((notification ? LANG.Edit : LANG.Add) + ' ' + LANG.Notification);
  modal
    .find(".beacon-primary-btn.button")
    .html(
      notification
        ? LANG.Edit + '<i class="edit icon"></i>'
        : LANG.Add + '<i class="add icon"></i>'
    );
  modal.find("input[name=ID]").val(notification ? notification.ID : null);
  modal.find("input[name=Name]").val(notification ? notification.Name : null);
  modal.find("input[name=Tag]").val(notification ? notification.Tag : null);
  setFormSelectValue(modal.find("select[name=Type]"), String(current.Type || 0));
  modal.find("input[name=URL]").val(notification ? notification.URL : null);
  modal
    .find("textarea[name=RequestHeader]")
    .val(notification ? notification.RequestHeader : null);
  modal
    .find("textarea[name=RequestBody]")
    .val(notification ? notification.RequestBody : null);
  modal
    .find("select[name=RequestMethod]")
    .val(notification ? notification.RequestMethod : 1);
  modal
    .find("select[name=RequestType]")
    .val(notification ? notification.RequestType : 1);
  modal.find("input[name=TelegramToken]").val(current.TelegramToken || "");
  modal.find("input[name=TelegramChatID]").val(current.TelegramChatID || "");
  modal.find("input[name=SMTPHost]").val(current.SMTPHost || "");
  modal.find("input[name=SMTPPort]").val(current.SMTPPort || 465);
  modal.find("input[name=SMTPUsername]").val(current.SMTPUsername || "");
  modal.find("input[name=SMTPPassword]").val(current.SMTPPassword || "");
  modal.find("input[name=EmailTo]").val(current.EmailTo || "");
  if (notification && notification.VerifySSL) {
    modal.find(".ui.nf-ssl.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.nf-ssl.checkbox").checkbox("set unchecked");
  }
  modal.find(".ui.nf-smtp-tls.checkbox").checkbox(
    notification && !current.SMTPTLS ? "set unchecked" : "set checked"
  );
  modal.find(".ui.nf-skip-check.checkbox").checkbox("set unchecked");
  notificationTypeChanged();
  showFormModal(
    ".notification.modal",
    "#notificationForm",
    "/api/notification"
  );
}

function notificationTypeChanged() {
  const type = parseInt($("#notificationForm [name=Type]").val(), 10) || 0;
  $(".notification-webhook-fields").toggle(type === 0);
  $(".notification-telegram-fields").toggle(type === 1);
  $(".notification-email-fields").toggle(type === 2);
  $(".notification-test-button").toggle(type !== 0);
}

function notificationFormData() {
  return $("#notificationForm")
    .serializeArray()
    .reduce(function (data, item) {
      data[item.name] = item.name === "ID" || item.name === "Type" ||
        item.name === "RequestMethod" || item.name === "RequestType" ||
        item.name === "SMTPPort"
        ? parseInt(item.value, 10) || 0
        : item.value;
      return data;
    }, {});
}

function testNotificationMethod(button) {
  if (button.hasClass("loading")) {
    return;
  }
  button.addClass("loading");
  const modal = $(".notification.modal");
  $.ajax({
    url: "/api/notification/verify",
    type: "POST",
    contentType: "application/json",
    data: JSON.stringify(notificationFormData()),
  })
    .done(function (resp) {
      alert(
        resp.code === 200
          ? modal.attr("data-test-success")
          : modal.attr("data-test-failed") + ": " + resp.message
      );
    })
    .fail(function (err) {
      alert(modal.attr("data-test-failed") + ": " + extractAjaxError(err));
    })
    .always(function () {
      button.removeClass("loading");
    });
}

function addOrEditDDNS(ddns) {
  const modal = $(".ddns.modal");
  modal.children(".header").text((ddns ? LANG.Edit : LANG.Add));
  modal
    .find(".beacon-primary-btn.button")
    .html(
      ddns
        ? LANG.Edit + '<i class="edit icon"></i>'
        : LANG.Add + '<i class="add icon"></i>'
    );
  modal.find("input[name=ID]").val(ddns ? ddns.ID : null);
  modal.find("input[name=Name]").val(ddns ? ddns.Name : null);
  modal.find("input[name=DomainsRaw]").val(ddns ? ddns.DomainsRaw : null);
  modal.find("input[name=AccessID]").val(ddns ? ddns.AccessID : null);
  modal.find("input[name=AccessSecret]").val(ddns ? ddns.AccessSecret : null);
  modal.find("input[name=MaxRetries]").val(ddns ? ddns.MaxRetries : 3);
  modal.find("input[name=WebhookURL]").val(ddns ? ddns.WebhookURL : null);
  modal
    .find("textarea[name=WebhookHeaders]")
    .val(ddns ? ddns.WebhookHeaders : null);
  modal
    .find("textarea[name=WebhookRequestBody]")
    .val(ddns ? ddns.WebhookRequestBody : null);
  modal
    .find("select[name=Provider]")
    .val(ddns ? ddns.Provider : 0);
  modal
    .find("select[name=WebhookMethod]")
    .val(ddns ? ddns.WebhookMethod : 1);
  modal
    .find("select[name=WebhookRequestType]")
    .val(ddns ? ddns.WebhookRequestType : 1);
  if (ddns && ddns.EnableIPv4) {
    modal.find(".ui.enableipv4.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.enableipv4.checkbox").checkbox("set unchecked");
  }
  if (ddns && ddns.EnableIPv6) {
    modal.find(".ui.enableipv6.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.enableipv6.checkbox").checkbox("set unchecked");
  }
  showFormModal(
    ".ddns.modal",
    "#ddnsForm",
    "/api/ddns"
  );
}

function addOrEditNAT(nat) {
  requireTwoFactorGrant(function () {
    showNATModal(nat);
  });
}

function showNATModal(nat) {
  const modal = $(".nat.modal");
  modal.children(".header").text((nat ? LANG.Edit : LANG.Add));
  modal
    .find(".beacon-primary-btn.button")
    .html(
      nat
        ? LANG.Edit + '<i class="edit icon"></i>'
        : LANG.Add + '<i class="add icon"></i>'
    );
  modal.find("input[name=ID]").val(nat ? nat.ID : null);
  modal.find("input[name=ServerID]").val(nat ? nat.ServerID : null);
  modal.find("input[name=Name]").val(nat ? nat.Name : null);
  modal.find("input[name=Host]").val(nat ? nat.Host : null);
  modal.find("input[name=Domain]").val(nat ? nat.Domain : null);
  showFormModal(
    ".nat.modal",
    "#natForm",
    "/api/nat"
  );
}

// 最近一次得知的授权到期时间（毫秒），未启用双重验证时为 Infinity，未知时为 null。
// 供必须在用户手势内同步决策的场景（打开终端新窗口）使用，以服务端校验为准
let twoFactorGrantExpiresAt = null;

function updateTwoFactorGrantState(result) {
  if (!result) return;
  twoFactorGrantExpiresAt = result.enabled ? Date.now() + (result.grantRemaining || 0) * 1000 : Infinity;
}

function refreshTwoFactorGrantState() {
  return $.get("/api/totp").done(function (resp) {
    if (resp.code == 200) updateTwoFactorGrantState(resp.result);
  });
}

// 敏感操作二次验证授权：启用双重验证后，终端、文件管理、计划任务、NAT
// 需在验证通过后的 30 分钟内操作；已授权或无需授权时直接执行 callback。
function requireTwoFactorGrant(callback) {
  if ($(".two-factor-grant.modal").length === 0) {
    callback();
    return;
  }
  refreshTwoFactorGrantState()
    .done(function (resp) {
      if (resp.code != 200) {
        alert("Request failed (" + resp.code + "): " + resp.message);
      } else if (!resp.result || !resp.result.enabled || resp.result.grantRemaining > 0) {
        callback();
      } else {
        showTwoFactorGrantModal(callback);
      }
    })
    .fail(function (err) {
      alert("Request failed: " + extractAjaxError(err));
    });
}

// 通行密钥（WebAuthn）。服务端返回 base64url 编码的选项，浏览器 API 需要 ArrayBuffer；
// 提交给服务端的结果再编码回 base64url JSON。
const nzPasskey = (function () {
  function toBuffer(value) {
    const base64 = String(value).replace(/-/g, "+").replace(/_/g, "/");
    const binary = atob(base64 + "===".slice((base64.length + 3) % 4));
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    return bytes.buffer;
  }

  function toBase64URL(buffer) {
    const bytes = new Uint8Array(buffer);
    let binary = "";
    for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]);
    return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function decodeDescriptors(list) {
    return (list || []).map(function (d) {
      return Object.assign({}, d, { id: toBuffer(d.id) });
    });
  }

  function supported() {
    return !!(window.isSecureContext && window.PublicKeyCredential && navigator.credentials);
  }

  function postJSON(url, data) {
    return Promise.resolve($.ajax({
      url: url,
      type: "POST",
      contentType: "application/json",
      // 显式携带 CSRF 头：密码登录后二次验证页经 document.write 渲染，重新加载的 jQuery 没有 $.ajaxSetup 的全局设置
      headers: { "X-CSRF-Token": getCSRFToken() },
      data: JSON.stringify(data || {}),
    }));
  }

  // 取出 {code, message, result: {publicKey}} 响应中的 WebAuthn 选项
  function unwrap(resp) {
    if (!resp || resp.code != 200 || !resp.result || !resp.result.publicKey) {
      throw new Error((resp && resp.message) || "Passkey request failed");
    }
    return resp.result.publicKey;
  }

  function ensureSupported() {
    if (!supported()) throw new Error("Passkey is not supported in this browser or origin; please access via HTTPS");
  }

  // 调用 navigator.credentials.get，返回可提交给服务端的断言 JSON 字符串
  async function get(options) {
    ensureSupported();
    const publicKey = Object.assign({}, options, { challenge: toBuffer(options.challenge) });
    if (options.allowCredentials) publicKey.allowCredentials = decodeDescriptors(options.allowCredentials);
    const cred = await navigator.credentials.get({ publicKey: publicKey });
    if (!cred) throw new Error("Passkey operation was cancelled");
    const r = cred.response;
    return JSON.stringify({
      id: cred.id,
      rawId: toBase64URL(cred.rawId),
      type: cred.type,
      authenticatorAttachment: cred.authenticatorAttachment || undefined,
      clientExtensionResults: cred.getClientExtensionResults ? cred.getClientExtensionResults() : {},
      response: {
        authenticatorData: toBase64URL(r.authenticatorData),
        clientDataJSON: toBase64URL(r.clientDataJSON),
        signature: toBase64URL(r.signature),
        userHandle: r.userHandle ? toBase64URL(r.userHandle) : undefined,
      },
    });
  }

  // 调用 navigator.credentials.create，返回可提交给服务端的注册结果对象
  async function create(options) {
    ensureSupported();
    const publicKey = Object.assign({}, options, {
      challenge: toBuffer(options.challenge),
      user: Object.assign({}, options.user, { id: toBuffer(options.user.id) }),
      excludeCredentials: decodeDescriptors(options.excludeCredentials),
    });
    const cred = await navigator.credentials.create({ publicKey: publicKey });
    if (!cred) throw new Error("Passkey operation was cancelled");
    const r = cred.response;
    return {
      id: cred.id,
      rawId: toBase64URL(cred.rawId),
      type: cred.type,
      authenticatorAttachment: cred.authenticatorAttachment || undefined,
      clientExtensionResults: cred.getClientExtensionResults ? cred.getClientExtensionResults() : {},
      response: {
        attestationObject: toBase64URL(r.attestationObject),
        clientDataJSON: toBase64URL(r.clientDataJSON),
        transports: r.getTransports ? r.getTransports() : [],
      },
    };
  }

  // 已登录会话的二次验证：返回断言 JSON 字符串，随敏感操作请求一并提交
  function verify() {
    try {
      ensureSupported();
    } catch (err) {
      return Promise.reject(err);
    }
    return postJSON("/api/passkey", { operation: "verify-options" }).then(unwrap).then(get);
  }

  function errorMessage(err) {
    if (err && err.name === "NotAllowedError") return "Passkey operation was cancelled or timed out";
    if (err && err.name === "InvalidStateError") return "This authenticator has already registered a passkey";
    if (err && err.name === "SecurityError") return "Passkey is not supported on this origin; please access via HTTPS";
    if (err && (err.responseJSON !== undefined || err.responseText !== undefined)) return extractAjaxError(err);
    return (err && err.message) || String(err);
  }

  // Signal API：通知浏览器（及背后的密码管理器）某个通行密钥已在服务端删除，由其移除或隐藏。
  // 仅在设置页手动删除成功后调用；浏览器不支持、或凭据不属于当前域名（浏览器不允许跨域通知）时静默跳过。
  // 始终返回成功的 Promise，结果不影响后续流程。
  function signalUnknown(rpId, credentialId) {
    try {
      if (!rpId || !credentialId || rpId !== window.location.hostname ||
        !window.PublicKeyCredential || typeof PublicKeyCredential.signalUnknownCredential !== "function") {
        return Promise.resolve();
      }
      return PublicKeyCredential.signalUnknownCredential({ rpId: rpId, credentialId: credentialId }).catch(function () {});
    } catch (err) {
      return Promise.resolve();
    }
  }

  return { supported: supported, postJSON: postJSON, unwrap: unwrap, get: get, create: create, verify: verify, signalUnknown: signalUnknown, errorMessage: errorMessage };
})();

function verifyTwoFactorGrant(code) {
  return $.ajax({
    url: "/api/totp",
    type: "POST",
    contentType: "application/json",
    data: JSON.stringify({ operation: "grant", code: code }),
  }).done(function (resp) {
    if (resp.code == 200) updateTwoFactorGrantState(resp.result);
  });
}

// 用通行密钥代替动态验证码完成敏感操作授权，返回与 verifyTwoFactorGrant 相同结构的响应
function verifyTwoFactorGrantWithPasskey() {
  return nzPasskey
    .verify()
    .then(function (assertion) {
      return nzPasskey.postJSON("/api/passkey", { operation: "grant", passkey: assertion });
    })
    .then(function (resp) {
      if (resp.code == 200) updateTwoFactorGrantState(resp.result);
      return resp;
    });
}

// openWindow 为 true 时，callback 以窗口名为参数，向该窗口提交以打开新页面
function showTwoFactorGrantModal(callback, openWindow) {
  const modal = $(".two-factor-grant.modal");
  const form = modal.find("form");
  const btn = modal.find(".beacon-primary-btn.button");
  const input = form.find("input[name=TwoFactorCode]");
  let verified = false;
  let pendingOpen = false;
  form.children(".message").remove();
  input.val("");
  btn.removeClass("loading");
  input.off("keydown.twoFactorGrant").on("keydown.twoFactorGrant", function (e) {
    if (e.key === "Enter") {
      e.preventDefault();
      btn.trigger("click");
    }
  });
  // 通行密钥代替动态验证码完成授权。通行密钥验证需要当前页面保持焦点，不预开窗口
  const passkeyBtn = modal.find(".passkey-verify.button");
  passkeyBtn.removeClass("loading");
  passkeyBtn.off("click.twoFactorGrant").on("click.twoFactorGrant", function (e) {
    e.preventDefault();
    if (btn.hasClass("loading") || passkeyBtn.hasClass("loading")) {
      return;
    }
    // 已验证但新窗口被拦截：本次点击是新的用户手势，直接打开
    if (pendingOpen) {
      callback("_blank");
      modal.modal("hide");
      return;
    }
    form.children(".message").remove();
    passkeyBtn.addClass("loading");
    verifyTwoFactorGrantWithPasskey()
      .then(function (resp) {
        if (resp.code != 200) {
          form.append($('<div class="ui negative message"></div>').text(resp.message));
          return;
        }
        if (!openWindow) {
          verified = true;
          modal.modal("hide");
          return;
        }
        if (!navigator.userActivation || navigator.userActivation.isActive) {
          callback("_blank");
          modal.modal("hide");
          return;
        }
        pendingOpen = true;
        form.append($('<div class="ui positive message"></div>').text(modal.data("reopen-prompt")));
      })
      .catch(function (err) {
        form.append($('<div class="ui negative message"></div>').text(nzPasskey.errorMessage(err)));
      })
      .finally(function () {
        passkeyBtn.removeClass("loading");
      });
  });
  modal
    .modal({
      closable: true,
      autofocus: false,
      onVisible: function () {
        input.trigger("focus");
      },
      onApprove: function () {
        if (btn.hasClass("loading")) {
          return false;
        }
        // 已验证但新窗口被拦截：本次点击是新的用户手势，直接打开
        if (pendingOpen) {
          callback("_blank");
          modal.modal("hide");
          return false;
        }
        form.children(".message").remove();
        btn.addClass("loading");
        const targetName = "beacon-grant-" + Date.now();
        // 触屏浏览器在异步回调里打开新窗口会被拦截，点击确认时先同步打开空白窗口；
        // 桌面浏览器点击后数秒内仍允许打开，验证通过后再开，避免先跳到空白页
        let target = openWindow && window.matchMedia("(pointer: coarse)").matches ? window.open("", targetName) : null;
        verifyTwoFactorGrant(input.val())
          .done(function (resp) {
            if (resp.code != 200) {
              form.append($('<div class="ui negative message"></div>').text(resp.message));
              return;
            }
            if (!openWindow) {
              verified = true;
              modal.modal("hide");
              return;
            }
            if (target) {
              callback(targetName);
              target = null;
              modal.modal("hide");
              return;
            }
            // 桌面端直接以 _blank 提交，不经 window.open 预开 about:blank，避免先出现空白标签页；
            // 点击确认的瞬时激活已失效时提交会被静默拦截，改为提示再点一次
            if (!navigator.userActivation || navigator.userActivation.isActive) {
              callback("_blank");
              modal.modal("hide");
              return;
            }
            pendingOpen = true;
            form.append($('<div class="ui positive message"></div>').text(modal.data("reopen-prompt")));
          })
          .fail(function (err) {
            form.append($('<div class="ui negative message"></div>').text(extractAjaxError(err)));
          })
          .always(function () {
            if (target) target.close();
            btn.removeClass("loading");
          });
        return false;
      },
      // 等验证弹窗完全关闭后再继续，避免与随后打开的表单弹窗冲突
      onHidden: function () {
        if (verified) {
          callback();
        }
      },
    })
    .modal("show");
}

// 终端在新窗口打开，必须在点击事件内同步决策：经 requireTwoFactorGrant 异步回调后再打开会失去用户手势，
// 移动端浏览器会按弹窗拦截。授权状态未知或缓存与服务端不一致时，由 /terminal 在新标签页内显示验证页兜底
function connectToServer(id) {
  const params = { Host: window.location.host, Protocol: window.location.protocol, ID: id };
  if ($(".two-factor-grant.modal").length === 0 || twoFactorGrantExpiresAt === null || twoFactorGrantExpiresAt > Date.now()) {
    post('/terminal', params);
    return;
  }
  showTwoFactorGrantModal(function (target) {
    post('/terminal', params, 'post', target);
  }, true);
}

$(function () {
  if ($(".two-factor-grant.modal").length > 0 && $("[onclick^='connectToServer']").length > 0) {
    refreshTwoFactorGrantState();
  }
});

function post(path, params, method = 'post', target = '_blank') {
  const form = document.createElement('form');
  form.method = method;
  form.action = path;
  form.target = target;

  for (const key in params) {
    if (params.hasOwnProperty(key)) {
      const hiddenField = document.createElement('input');
      hiddenField.type = 'hidden';
      hiddenField.name = key;
      hiddenField.value = params[key];
      form.appendChild(hiddenField);
    }
  }
  const csrfToken = getCSRFToken();
  if (csrfToken) {
    const csrfField = document.createElement('input');
    csrfField.type = 'hidden';
    csrfField.name = '_csrf';
    csrfField.value = csrfToken;
    form.appendChild(csrfField);
  }
  document.body.appendChild(form);
  form.submit();
  document.body.removeChild(form);
}

function issueNewApiToken(apiToken) {
  const modal = $(".api.modal");
  modal.children(".header").text((apiToken ? LANG.Edit : LANG.Add) + ' ' + "API Token");
  modal
    .find(".beacon-primary-btn.button")
    .html(
      apiToken ? LANG.Edit + '<i class="edit icon"></i>' : LANG.Add + '<i class="add icon"></i>'
    );
  modal.find("input[name=Note]").val(apiToken ? apiToken.Note : null);
  modal.find("input[name=TwoFactorCode]").val("");
  showFormModal(".api.modal", "#apiForm", "/api/token", null, showIssuedApiToken);
}

// 用通行密钥代替动态验证码签发 API Token：断言写入隐藏字段后触发确认，
// 表单在点击确认时同步读取，随后立即清空（断言只能使用一次）
function issueNewApiTokenWithPasskey(button) {
  const $btn = $(button);
  const modal = $(".api.modal");
  const field = modal.find("input[name=PasskeyAssertion]");
  if ($btn.hasClass("loading")) return;
  modal.find("form").children(".message").remove();
  $btn.addClass("loading");
  nzPasskey.verify()
    .then(function (assertion) {
      field.val(assertion);
      modal.find(".beacon-primary-btn.button").trigger("click");
    })
    .catch(function (err) {
      modal.find("form").append(
        $('<div class="ui negative message"></div>').text(nzPasskey.errorMessage(err))
      );
    })
    .finally(function () {
      field.val("");
      $btn.removeClass("loading");
    });
}

function showIssuedApiToken(resp) {
  const token = resp && resp.result ? resp.result.token : "";
  if (!token) {
    window.location.reload();
    return;
  }
  $(".api.modal").modal("hide");
  const modal = $(".issued-api-token.modal");
  modal.find("input[name=IssuedToken]").val(token);
  setTimeout(function () {
    modal.modal({
      closable: false,
      onHidden: function () {
        modal.find("input[name=IssuedToken]").val("");
        window.location.reload();
      },
    }).modal("show");
  }, 350);
}

function copyIssuedApiToken(button) {
  const input = $(button).siblings("input[name=IssuedToken]")[0];
  if (!input) return;
  input.select();
  input.setSelectionRange(0, input.value.length);
  if (navigator.clipboard && window.isSecureContext) {
    navigator.clipboard.writeText(input.value);
  } else {
    document.execCommand("copy");
  }
}

function addOrEditServer(server, conf) {
  const modal = $(".server.modal");
  modal.children(".header").text((server ? LANG.Edit : LANG.Add) + ' ' + LANG.Server);
  modal
    .find(".beacon-primary-btn.button")
    .html(
      server ? LANG.Edit + '<i class="edit icon"></i>' : LANG.Add + '<i class="add icon"></i>'
    );
  modal.find("input[name=id]").val(server ? server.ID : null);
  modal.find("input[name=name]").val(server ? server.Name : null);
  modal.find("input[name=Tag]").val(server ? server.Tag : null);
  setSearchPickerValue(modal, "DDNSProfilesRaw", server ? server.DDNSProfilesRaw : []);
  modal
    .find("input[name=DisplayIndex]")
    .val(server ? server.DisplayIndex : null);
  modal.find("textarea[name=Note]").val(server ? server.Note : null);
  modal.find("textarea[name=PublicNote]").val(server ? server.PublicNote : null);
  modal.find("input[name=Link]").val(server ? server.Link || "" : "");
  if (server) {
    modal.find(".secret.field").attr("style", "");
    modal.find(".command.field").attr("style", "");
    modal.find(".command.hostSecret").text(server.Secret);
    modal.find("input[name=secret]").val(server.Secret);
  } else {
    modal.find(".secret.field").attr("style", "display:none");
    modal.find(".command.field").attr("style", "display:none");
    modal.find("input[name=secret]").val("");
  }
  if (server && server.EnableDDNS) {
    modal.find(".ui.enableddns.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.enableddns.checkbox").checkbox("set unchecked");
  }
  if (server && server.HideForGuest) {
    modal.find(".ui.hideforguest.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.hideforguest.checkbox").checkbox("set unchecked");
  }

  showFormModal(".server.modal", "#serverForm", "/api/server");
}

function normalizeServerBillingDate(value) {
  if (!value) return "";
  var s = String(value).trim();
  if (!s || s.indexOf("0001-01-01") === 0 || s.indexOf("0000-00-00") === 0) return "";
  if (s.length >= 10 && s[4] === "-" && s[7] === "-") return s.slice(0, 10);
  var d = new Date(s);
  if (isNaN(d.getTime()) || d.getFullYear() <= 1) return "";
  var m = String(d.getMonth() + 1).padStart(2, "0");
  var day = String(d.getDate()).padStart(2, "0");
  return d.getFullYear() + "-" + m + "-" + day;
}

function normalizeServerBillingLinkHref(raw) {
  var value = String(raw || "").trim();
  if (!value) return "";
  if (/^https?:\/\//i.test(value)) return value;
  if (/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(value)) return "";
  return "https://" + value;
}

function syncServerBillingLinkButton(form) {
  var href = normalizeServerBillingLinkHref(form.find("input[name=Link]").val());
  var btn = form.find(".server-billing-link-open");
  if (!btn.length) return;
  if (href) {
    btn.attr("href", href).removeClass("disabled").removeAttr("tabindex");
  } else {
    btn.attr("href", "#").addClass("disabled").attr("tabindex", "-1");
  }
}

function syncServerBillingLifetimeState(form) {
  var unit = String(form.find("[name=PriceUnit]").val() || "").trim();
  var isLifetime = unit === "永续" || unit === "永久" || unit.toLowerCase() === "lifetime";
  var wheel = form.find('.pne-wheel-date[data-target="EndDate"]');
  wheel.toggleClass("is-disabled", isLifetime);
  form.find('.pne-date-manual[data-target="EndDate"]').prop("disabled", isLifetime);
  if (isLifetime) {
    form.find("input[name=EndDate]").val("");
    form.find('.pne-date-manual[data-target="EndDate"]').val("");
    wheel.find(".pne-wheel-manual").removeClass("has-value");
  }
}

function editServerBilling(server) {
  if (!server || !server.ID) return;
  if (typeof beaconFillSubscriptionCurrencies === "function") {
    beaconFillSubscriptionCurrencies();
  }
  const modal = $(".server-billing.modal");
  const form = $("#serverBillingForm");
  const title = (typeof beaconT === "function" ? beaconT("ServerBillingInfo") : "Billing Info") +
    (server.Name ? " - " + server.Name : "");
  modal.children(".header").text(title);

  const startDate = normalizeServerBillingDate(server.StartDate);
  const endDate = normalizeServerBillingDate(server.EndDate);
  const defaultCurrency = (window.BEACON_SUBSCRIPTION && window.BEACON_SUBSCRIPTION.baseCurrency) || "";

  form.find("input[name=ID]").val(server.ID);
  form.find("input[name=StartDate]").val(startDate);
  form.find('.pne-date-manual[data-target="StartDate"]').val(startDate);
  form.find("input[name=EndDate]").val(endDate);
  form.find('.pne-date-manual[data-target="EndDate"]').val(endDate);
  form.find("input[name=Price]").val(server.Price || "");

  const currencySelect = form.find("select[name=Currency]");
  const currencyControl = initFormSelect(currencySelect);
  if (!currencyControl.is("select")) {
    currencyControl.addClass("currency-priority-dropdown");
    currencyControl.dropdown("setting", "onShow", function () {
      const menu = $(this).closest(".ui.dropdown").children(".menu");
      requestAnimationFrame(function () { menu.scrollTop(0); });
    });
  }
  setFormSelectValue(currencyControl, server.Currency || defaultCurrency);

  const unitSelect = form.find("select[name=PriceUnit]");
  const unitControl = initFormSelect(unitSelect, { forceSelection: false });
  setFormSelectValue(unitControl, server.PriceUnit || "");

  form.find("input[name=Link]").val(server.Link || "");
  syncServerBillingLinkButton(form);

  form.find("input[name=Link]")
    .off("input.serverBillingLink change.serverBillingLink")
    .on("input.serverBillingLink change.serverBillingLink", function () {
      syncServerBillingLinkButton(form);
    });

  form.find(".server-billing-link-open")
    .off("click.serverBillingLink")
    .on("click.serverBillingLink", function (e) {
      if ($(this).hasClass("disabled")) e.preventDefault();
    });

  form.find("select[name=PriceUnit]")
    .off("change.serverBillingUnit")
    .on("change.serverBillingUnit", function () {
      syncServerBillingLifetimeState(form);
    });

  const autoRenewalCheckbox = form.find(".server-billing-auto-renewal.checkbox");
  autoRenewalCheckbox.checkbox();
  autoRenewalCheckbox.checkbox(server.AutoRenewal ? "set checked" : "set unchecked");

  syncServerBillingLifetimeState(form);

  showFormModal(
    ".server-billing.modal",
    "#serverBillingForm",
    "/api/server/billing",
    function () {
      return {
        ID: parseInt(form.find("input[name=ID]").val(), 10) || 0,
        StartDate: form.find("input[name=StartDate]").val(),
        EndDate: form.find("input[name=EndDate]").val(),
        Price: form.find("input[name=Price]").val().trim(),
        PriceUnit: String(form.find("[name=PriceUnit]").val() || "").trim(),
        Currency: String(form.find("[name=Currency]").val() || "").trim(),
        Link: form.find("input[name=Link]").val().trim(),
        AutoRenewal: form.find("input[name=AutoRenewal]").is(":checked") ? "on" : "off",
      };
    },
    null,
    function () {
      if (window.BeaconDateWheel && typeof window.BeaconDateWheel.init === "function") {
        window.BeaconDateWheel.init(modal);
      }
      syncServerBillingLifetimeState(form);
    }
  );
}

function addOrEditMonitor(monitor) {
  const modal = $(".monitor.modal");
  modal.children(".header").text((monitor ? LANG.Edit : LANG.Add) + ' ' + LANG.Monitor);
  modal
    .find(".beacon-primary-btn.button")
    .html(
      monitor ? LANG.Edit + '<i class="edit icon"></i>' : LANG.Add + '<i class="add icon"></i>'
    );
  modal.find("input[name=ID]").val(monitor ? monitor.ID : null);
  modal.find("input[name=Name]").val(monitor ? monitor.Name : null);
  modal.find("input[name=Target]").val(monitor ? monitor.Target : null);
  modal.find("input[name=Duration]").val(monitor && monitor.Duration ? monitor.Duration : 30);
  modal.find("select[name=Type]").val(monitor ? monitor.Type : 1);
  modal.find("select[name=Cover]").val(monitor ? monitor.Cover : 0);
  modal.find("input[name=NotificationTag]").val(monitor ? monitor.NotificationTag : null);
  // 新建默认启用
  if (!monitor || !monitor.Disabled) {
    modal.find(".ui.nb-monitor-enabled.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.nb-monitor-enabled.checkbox").checkbox("set unchecked");
  }
  if (monitor && monitor.EnableShowInService) {
    modal.find(".ui.nb-show-in-service.checkbox").checkbox("set checked")
  } else {
    modal.find(".ui.nb-show-in-service.checkbox").checkbox("set unchecked")
  }
  if (monitor && monitor.Notify) {
    modal.find(".ui.nb-notify.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.nb-notify.checkbox").checkbox("set unchecked");
  }
  modal.find("input[name=MaxLatency]").val(monitor ? monitor.MaxLatency : null);
  modal.find("input[name=MinLatency]").val(monitor ? monitor.MinLatency : null);
  if (monitor && monitor.LatencyNotify) {
    modal.find(".ui.nb-lt-notify.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.nb-lt-notify.checkbox").checkbox("set unchecked");
  }
  if (monitor && monitor.EnableTriggerTask) {
    modal.find(".ui.nb-EnableTriggerTask.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.nb-EnableTriggerTask.checkbox").checkbox("set unchecked");
  }
  setSearchPickerValue(modal, "SkipServersRaw", monitor ? monitor.SkipServersRaw : []);
  setSearchPickerValue(modal, "FailTriggerTasksRaw", monitor ? monitor.FailTriggerTasksRaw : []);
  setSearchPickerValue(modal, "RecoverTriggerTasksRaw", monitor ? monitor.RecoverTriggerTasksRaw : []);
  showFormModal(".monitor.modal", "#monitorForm", "/api/monitor");
}

function addOrEditCron(cron) {
  requireTwoFactorGrant(function () {
    showCronModal(cron);
  });
}

function showCronModal(cron) {
  const modal = $(".cron.modal");
  modal.children(".header").text((cron ? LANG.Edit : LANG.Add) + ' ' + LANG.Cron);
  modal
    .find(".beacon-primary-btn.button")
    .html(
      cron ? LANG.Edit + '<i class="edit icon"></i>' : LANG.Add + '<i class="add icon"></i>'
    );
  modal.find("input[name=ID]").val(cron ? cron.ID : null);
  modal.find("input[name=Name]").val(cron ? cron.Name : null);
  modal.find("select[name=TaskType]").val(cron ? cron.TaskType : 0);
  modal.find("select[name=Cover]").val(cron ? cron.Cover : 0);
  modal.find("input[name=NotificationTag]").val(cron ? cron.NotificationTag : null);
  modal.find("input[name=Scheduler]").val(cron ? cron.Scheduler : null);
  setSearchPickerValue(modal, "ServersRaw", cron ? cron.ServersRaw : []);
  modal.find("textarea[name=Command]").val(cron ? cron.Command : null);
  if (cron && cron.PushSuccessful) {
    modal.find(".ui.push-successful.checkbox").checkbox("set checked");
  } else {
    modal.find(".ui.push-successful.checkbox").checkbox("set unchecked");
  }
  showFormModal(".cron.modal", "#cronForm", "/api/cron");
}

function deleteRequest(api) {
  $.ajax({
    url: api,
    type: "DELETE",
  })
    .done((resp) => {
      if (resp.code == 200) {
        if (resp.message) {
          alert(resp.message);
        } else {
          alert("Deleted successfully");
        }
        window.location.reload();
      } else {
        alert("Delete failed (" + resp.code + "): " + resp.message);
        confirmBtn.removeClass("loading");
      }
    })
    .fail((err) => {
      alert("Delete failed: " + extractAjaxError(err));
      confirmBtn.removeClass("loading");
    });
}

function manualTrigger(btn, cronId) {
  requireTwoFactorGrant(function () {
    triggerCron(btn, cronId);
  });
}

function triggerCron(btn, cronId) {
  $(btn).toggleClass("loading");
  $.ajax({
    url: "/api/cron/" + cronId + "/manual",
    type: "POST",
  })
    .done((resp) => {
      $(btn).toggleClass("loading");
      if (resp.code == 200) {
        $.suiAlert({
          title: "Triggered",
          type: "success",
          description: "Success",
          time: "0.5",
          position: "top-center",
        });
      } else {
        $.suiAlert({
          title: "Trigger Failed",
          type: "error",
          description: resp.code + ": " + resp.message,
          time: "3",
          position: "top-center",
        });
      }
    })
    .fail((err) => {
      $(btn).toggleClass("loading");
      $.suiAlert({
        title: "Trigger Failed",
        type: "error",
        description: extractAjaxError(err),
        time: "3",
        position: "top-center",
      });
    });
}

function logout(id) {
  $.post("/api/logout", JSON.stringify({ id: id }))
    .done(function (resp) {
      if (resp.code == 200) {
        $.suiAlert({
          title: "Logged Out",
          type: "success",
          description: "You have been logged out",
          time: "3",
          position: "top-center",
        });
        window.location.reload();
      } else {
        $.suiAlert({
          title: "Logout Failed",
          description: resp.code + ": " + resp.message,
          type: "error",
          time: "3",
          position: "top-center",
        });
      }
    })
    .fail(function (err) {
      $.suiAlert({
        title: "Logout Failed",
        description: extractAjaxError(err),
        type: "error",
        time: "3",
        position: "top-center",
      });
    });
}

// 远程搜索多选框（特定服务器、触发任务、特定订阅、DDNS 配置共用）：
// - 下拉列表按排序值降序、相同则 ID 升序排列（与各管理页一致；无排序值的按 ID 升序）；
// - 已选项在列表中显示为勾选，单击列表项切换选中，菜单保持打开便于连续多选；
// - 双击输入框切换为文本框，可直接编辑以逗号分隔的 ID，回车或失焦生效，Esc 放弃。
// 隐藏输入框的值为 JSON 数组（如 [1,2]），提交时沿用原有的 *Raw 解析逻辑。
const searchPicker = (function () {
  // 下拉框类名 → 搜索接口
  const sources = {
    servers: "/api/search-server",
    tasks: "/api/search-tasks",
    subscriptions: "/api/search-subscription",
    ddns: "/api/search-ddns",
  };
  const catalogPromises = {};

  function parseIDs(value) {
    const seen = {};
    const ids = [];
    const list = Array.isArray(value) ? value : String(value || "").match(/\d+/g) || [];
    list.forEach(function (raw) {
      const id = parseInt(raw, 10);
      if (id > 0 && !seen[id]) {
        seen[id] = true;
        ids.push(id);
      }
    });
    return ids;
  }

  function fetchSearch(url, word) {
    return fetch(url + "?word=" + encodeURIComponent(word), { cache: "no-store" })
      .then(function (resp) {
        if (!resp.ok) throw new Error("HTTP " + resp.status);
        return resp.json();
      })
      .then(function (data) {
        return sortItems((data && data.results || []).map(function (item) {
          return {
            id: Number(item.value),
            name: String(item.name || item.text || ""),
            displayIndex: Number(item.display_index) || 0,
          };
        }).filter(function (item) { return item.id > 0; }));
      });
  }

  // 排序值降序，相同则 ID 升序
  function sortItems(list) {
    return list.sort(function (a, b) {
      return b.displayIndex - a.displayIndex || a.id - b.id;
    });
  }

  // 全部条目（用于空搜索时的菜单和已选标签的名称），每个接口整页只成功加载一次；
  // 请求失败（断网、非 2xx）时清除缓存，下次打开菜单或回填时重新请求
  function loadCatalog(url) {
    if (!catalogPromises[url]) {
      catalogPromises[url] = fetchSearch(url, "")
        .then(function (list) {
          const names = {};
          list.forEach(function (item) { names[item.id] = item.name; });
          return { names: names, list: list };
        })
        .catch(function (error) {
          delete catalogPromises[url];
          throw error;
        });
    }
    return catalogPromises[url];
  }

  function create(root, url) {
    const $root = $(root);
    const $input = $root.children("input[type=hidden]");
    const $icon = $root.children("i.dropdown.icon");
    const $text = $root.children(".text");
    const $menu = $root.children(".menu");
    const $search = $('<input class="search" autocomplete="off" tabindex="0">');
    const $sizer = $('<span aria-hidden="true"></span>').css({
      position: "absolute", visibility: "hidden", height: 0, overflow: "hidden",
      whiteSpace: "pre", top: 0, left: 0,
    });
    const $editor = $('<input type="text" autocomplete="off" placeholder="1,2,3">').hide();
    if ($text.length) {
      $search.insertBefore($text);
    } else {
      $search.insertBefore($menu);
    }
    $root.append($sizer);
    $editor.insertAfter($root);

    let selected = [];
    let names = {};
    let items = [];
    let highlight = -1;
    let open = false;
    let loading = false;
    let editing = false;
    let seq = 0;
    let timer = null;

    function labelText(id) {
      return names[id] != null && names[id] !== "" ? names[id] : "ID:" + id;
    }

    function renderLabels() {
      $root.children("a.server-picker-label").remove();
      selected.forEach(function (id) {
        $('<a class="ui label server-picker-label"></a>')
          .attr({ "data-value": id, title: "ID:" + id })
          .text(labelText(id))
          .append('<i class="delete icon"></i>')
          .insertBefore($search);
      });
      $input.val(JSON.stringify(selected));
      $icon.toggleClass("clear", selected.length > 0);
    }

    function renderMenu() {
      const scrollTop = $menu.scrollTop();
      $menu.empty();
      if (!items.length) {
        $('<div class="message"></div>').text(loading ? "..." : "No results found.").appendTo($menu);
        return;
      }
      items.forEach(function (item, i) {
        const checked = selected.indexOf(item.id) >= 0;
        $('<div class="item"></div>')
          .attr("data-value", item.id)
          .toggleClass("selected", i === highlight)
          .append($('<i class="icon"></i>').addClass(checked ? "beacon-primary-font check square" : "square outline"))
          .append($('<span class="description"></span>').css({ color: "inherit", opacity: .6 }).text("ID:" + item.id))
          .append(document.createTextNode(item.name))
          .appendTo($menu);
      });
      $menu.scrollTop(scrollTop);
    }

    function scrollToHighlight() {
      const el = $menu.children(".item").get(highlight);
      if (el) el.scrollIntoView({ block: "nearest" });
    }

    function setItems(list, query) {
      items = list;
      list.forEach(function (item) { names[item.id] = item.name; });
      highlight = query && items.length ? 0 : -1;
      loading = false;
      renderMenu();
      renderLabels();
    }

    function refresh() {
      const query = $search.val().trim();
      const current = ++seq;
      clearTimeout(timer);
      if (!items.length) {
        loading = true;
        renderMenu();
      }
      const run = function () {
        (query ? fetchSearch(url, query) : loadCatalog(url).then(function (catalog) { return catalog.list; }))
          .then(function (list) {
            if (current !== seq) return;
            setItems(list, query);
          })
          .catch(function () {
            if (current !== seq) return;
            setItems([], query);
          });
      };
      if (query) {
        timer = setTimeout(run, 200);
      } else {
        run();
      }
    }

    function updateSearch() {
      const value = $search.val();
      $text.toggleClass("filtered", value.length > 0);
      $sizer.text(value);
      $search.css("width", value ? $sizer[0].offsetWidth + 8 + "px" : "");
    }

    function show() {
      if (!open) {
        open = true;
        $root.addClass("active visible");
        $menu.addClass("transition visible");
        refresh();
      }
      $search.trigger("focus");
    }

    function hide() {
      if (!open) return;
      open = false;
      seq++;
      clearTimeout(timer);
      $root.removeClass("active visible");
      $menu.removeClass("transition visible");
      if ($search.val()) {
        $search.val("");
        updateSearch();
        items = [];
      }
      highlight = -1;
    }

    function toggleItem(id) {
      const index = selected.indexOf(id);
      if (index >= 0) {
        selected.splice(index, 1);
      } else {
        selected.push(id);
      }
      renderLabels();
      if (open) renderMenu();
    }

    function setSelected(ids) {
      selected = parseIDs(ids);
      renderLabels();
      if (open) renderMenu();
      if (!selected.length) return;
      loadCatalog(url).then(function (catalog) {
        Object.keys(catalog.names).forEach(function (id) {
          if (!(id in names)) names[id] = catalog.names[id];
        });
        renderLabels();
      }).catch(function () {
        // 加载失败时标签保留 ID:x，下次打开菜单会重试并补上名称
      });
    }

    function startEdit() {
      hide();
      editing = true;
      $root.hide();
      $editor.val(selected.join(",")).show().trigger("focus");
      const length = $editor.val().length;
      $editor[0].setSelectionRange(length, length);
    }

    function finishEdit(apply) {
      if (!editing) return;
      editing = false;
      const value = $editor.val();
      $editor.hide();
      $root.show();
      if (apply) setSelected(value);
    }

    // 保持焦点在搜索框上，点击标签、图标、菜单项时菜单不因失焦而关闭
    $root.on("mousedown", function (e) {
      if (e.target !== $search[0]) e.preventDefault();
    });

    $root.on("click", function (e) {
      const $target = $(e.target);
      if ($target.closest($menu).length) return;
      const $remove = $target.closest("a.server-picker-label > .delete.icon");
      if ($remove.length) {
        toggleItem(parseInt($remove.parent().attr("data-value"), 10));
        if (open) $search.trigger("focus");
        return;
      }
      if ($target.is($icon)) {
        if ($icon.hasClass("clear")) {
          setSelected([]);
          if (open) $search.trigger("focus");
        } else if (open) {
          hide();
        } else {
          show();
        }
        return;
      }
      show();
    });

    $root.on("dblclick", function (e) {
      const $target = $(e.target);
      if (!document.contains(e.target) || $target.closest($menu).length ||
        $target.closest(".delete.icon").length || $target.is($icon) ||
        ($target.is($search) && $search.val())) {
        return;
      }
      e.preventDefault();
      startEdit();
    });

    $menu.on("click", ".item", function () {
      highlight = $(this).index();
      toggleItem(parseInt($(this).attr("data-value"), 10));
      $search.trigger("focus");
    });

    $search.on("input", function () {
      updateSearch();
      if (!open) {
        show();
      } else {
        refresh();
      }
    });

    $search.on("blur", function () {
      hide();
    });

    $search.on("keydown", function (e) {
      switch (e.key) {
        case "ArrowDown":
        case "ArrowUp":
          e.preventDefault();
          if (!open) {
            show();
            return;
          }
          if (!items.length) return;
          if (e.key === "ArrowDown") {
            highlight = highlight < items.length - 1 ? highlight + 1 : highlight;
          } else {
            highlight = highlight > 0 ? highlight - 1 : 0;
          }
          renderMenu();
          scrollToHighlight();
          return;
        case "Enter":
          e.preventDefault();
          if (open && highlight >= 0 && items[highlight]) {
            toggleItem(items[highlight].id);
          } else if (!open) {
            show();
          }
          return;
        case "Escape":
          if (open) {
            // 只关闭菜单，不触发外层弹窗的 Esc 关闭
            e.preventDefault();
            e.stopPropagation();
            hide();
          }
          return;
        case "Backspace":
          if (!$search.val() && selected.length) {
            toggleItem(selected[selected.length - 1]);
          }
          return;
        case "Tab":
          hide();
          return;
      }
    });

    $editor.on("keydown", function (e) {
      if (e.key === "Enter") {
        e.preventDefault();
        finishEdit(true);
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        finishEdit(false);
      }
    });

    $editor.on("blur", function () {
      finishEdit(true);
    });

    setSelected(parseIDs($input.val()));

    return {
      setValue: function (ids) {
        finishEdit(false);
        hide();
        setSelected(ids);
      },
    };
  }

  return {
    selector: Object.keys(sources).map(function (type) {
      return ".ui." + type + ".search.dropdown";
    }).join(","),
    init: function (root) {
      const $root = $(root);
      if (!$root.data("searchPicker")) {
        const type = Object.keys(sources).filter(function (name) {
          return $root.hasClass(name);
        })[0];
        if (!type) return null;
        $root.data("searchPicker", create(root, sources[type]));
      }
      return $root.data("searchPicker");
    },
  };
})();

// 设置 $scope 内隐藏输入框名为 name 的远程搜索多选框的选中项
function setSearchPickerValue($scope, name, ids) {
  $scope.find("input[type=hidden]").filter(function () {
    return this.name === name;
  }).closest(searchPicker.selector).each(function () {
    const picker = searchPicker.init(this);
    if (picker) picker.setValue(ids);
  });
}

$(document).ready(() => {
  try {
    $(searchPicker.selector).each(function () {
      searchPicker.init(this);
    });
  } catch (error) { }
});
