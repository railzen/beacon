(function () {
  function td(text, label, className) {
    var cell = document.createElement("td");
    if (className) cell.className = className;
    if (label) cell.setAttribute("data-label", label);
    cell.textContent = text == null ? "" : String(text);
    return cell;
  }

  // 模板打印 *bool 时，空指针是 <nil>，true/false 原样输出。
  function goBool(value) {
    if (value == null) return "<nil>";
    return String(value);
  }

  function iconButton(icon, onclick) {
    var button = document.createElement("button");
    button.type = "button";
    button.className = "ui button";
    button.onclick = onclick;
    var i = document.createElement("i");
    i.className = icon + " icon";
    button.appendChild(i);
    return button;
  }

  function actionCell(label, buttons) {
    var cell = document.createElement("td");
    cell.setAttribute("data-label", label);
    var wrap = document.createElement("div");
    wrap.className = "ui mini icon buttons";
    buttons.forEach(function (button) { wrap.appendChild(button); });
    cell.appendChild(wrap);
    return cell;
  }

  function confirmDelete(titleKey, messageKey, url) {
    return function () {
      showConfirm(beaconT(titleKey), beaconT(messageKey), deleteRequest, url);
    };
  }

  function installFlags(install) {
    return (install.tls ? " --tls" : "") + (install.disableCommandExecute ? " --disable-command-execute" : "");
  }

  function agentScript(install) {
    return install.siteLanguage === "zh-CN"
      ? "https://raw.githubusercontent.com/railzen/beacon/main/script/beacon.sh"
      : "https://raw.githubusercontent.com/railzen/beacon/main/script/install_en.sh";
  }

  function linuxInstall(install, secret) {
    if (!install.grpcHost) return beaconT("NoDomainAlert");
    return "curl -L " + agentScript(install) + " -o beacon.sh && chmod +x beacon.sh && ./beacon.sh install_agent " +
      install.grpcHost + " " + install.effectivePort + " " + secret + installFlags(install);
  }

  function windowsInstall(install, secret) {
    if (!install.grpcHost) return beaconT("NoDomainAlert");
    return "[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Ssl3 -bor [Net.SecurityProtocolType]::Tls -bor [Net.SecurityProtocolType]::Tls11 -bor [Net.SecurityProtocolType]::Tls12;set-ExecutionPolicy RemoteSigned;Invoke-WebRequest https://raw.githubusercontent.com/railzen/beacon/main/script/extras/install.ps1 -OutFile C:\\beacon-install.ps1;powershell.exe C:\\beacon-install.ps1 " +
      install.grpcHost + ":" + install.effectivePort + " " + secret + installFlags(install);
  }

  function macInstall(install, secret) {
    if (!install.grpcHost) return beaconT("NoDomainAlert");
    return "curl -L https://raw.githubusercontent.com/railzen/beacon/main/script/extras/install.command -o beacon.command && chmod +x beacon.command && sudo ./beacon.command install_agent " +
      install.grpcHost + " " + install.effectivePort + " " + secret + installFlags(install);
  }

  function discoverCommand(install) {
    if (!install.grpcHost) return beaconT("NoDomainAlert");
    if (!install.discoverKey) return beaconT("DiscoverDisabledAlert");
    return "curl -L " + agentScript(install) + " -o beacon.sh && chmod +x beacon.sh && ./beacon.sh discover_agent " +
      install.grpcHost + " " + install.effectivePort + " " + install.discoverKey + installFlags(install);
  }

  function copyButton(text, icon) {
    var button = document.createElement("button");
    button.type = "button";
    button.className = "ui icon green mini button";
    button.setAttribute("data-clipboard-text", text);
    button.setAttribute("data-tooltip", beaconT("ClickToCopy"));
    var i = document.createElement("i");
    i.className = icon + " icon";
    button.appendChild(i);
    return button;
  }

  window.beaconRenderAdminServers = function () {
    var tbody = document.getElementById("server-rows");
    if (!tbody) return;
    var serverData = beaconAPI("/api/admin/servers");
    var servers = (serverData.servers || []);
    window.BEACON_SERVER_GROUPS = uniqueSortedGroups(servers.map(function (s) { return s.Tag; }));
    beaconAttachGroupPicker("#serverForm input[name=Tag]", function () { return window.BEACON_SERVER_GROUPS || []; });
    window.BEACON_SUBSCRIPTION = {
      baseCurrency: serverData.baseCurrency || "",
      currencies: serverData.currencies || []
    };
    beaconFillSubscriptionCurrencies();
    var install = beaconAPI("/api/admin/install");
    var discover = document.querySelector("[data-beacon-discover]");
    if (discover) discover.setAttribute("data-clipboard-text", discoverCommand(install));
    tbody.textContent = "";
    servers.forEach(function (server) {
      var row = document.createElement("tr");
      row.className = "server-row";
      var select = document.createElement("td");
      select.setAttribute("data-label", beaconT("SelectAll"));
      var box = document.createElement("input");
      box.type = "checkbox";
      box.className = "beacon-servers";
      box.value = server.ID;
      box.style.marginRight = "10px";
      select.appendChild(box);
      if (server.ShowCountryFlag) {
        var flag = document.createElement("i");
        flag.className = "fi fi-" + (server.CountryCode || "un");
        select.appendChild(flag);
      }
      row.appendChild(select);
      row.appendChild(td(server.ID + "(" + server.DisplayIndex + ")", "ID(" + beaconT("DisplayIndex") + ")"));
      row.appendChild(td(server.Name, beaconT("Name")));
      row.appendChild(td(server.Tag, beaconT("ServerGroup")));
      var ip = document.createElement("td");
      ip.setAttribute("data-label", "IP");
      ip.style.whiteSpace = "nowrap";
      ip.style.verticalAlign = "middle";
      var ipWrap = document.createElement("div");
      ipWrap.style.cssText = "display: flex; justify-content: space-between; align-items: center;";
      var ipText = document.createElement("span");
      ipText.className = "server-ip-address";
      ipText.style.whiteSpace = "normal";
      ipText.textContent = server.IP || "";
      var ipCopy = document.createElement("button");
      ipCopy.type = "button";
      ipCopy.className = "ui icon mini button ip-copy";
      ipCopy.setAttribute("data-clipboard-text", server.IP || "");
      ipCopy.setAttribute("data-tooltip", beaconT("ClickToCopy") + " IPv4");
      ipCopy.style.cssText = "margin-left: 2px; flex-shrink: 0;";
      var copyIcon = document.createElement("i");
      copyIcon.className = "copy icon";
      ipCopy.appendChild(copyIcon);
      ipWrap.appendChild(ipText);
      ipWrap.appendChild(ipCopy);
      ip.appendChild(ipWrap);
      row.appendChild(ip);
      row.appendChild(td(server.Version || "", beaconT("VersionNumber")));
      row.appendChild(td(server.EnableDDNS ? "Yes" : "No", beaconT("EnableDDNS")));
      row.appendChild(td(server.HideForGuest ? "Yes" : "No", beaconT("HideForGuest")));
      var secret = document.createElement("td");
      secret.setAttribute("data-label", beaconT("Secret"));
      secret.appendChild(copyButton(server.Secret || "", "copy"));
      row.appendChild(secret);
      var oneKey = document.createElement("td");
      oneKey.setAttribute("data-label", beaconT("OneKeyInstall"));
      oneKey.appendChild(copyButton(linuxInstall(install, server.Secret || ""), "linux"));
      oneKey.appendChild(copyButton(windowsInstall(install, server.Secret || ""), "windows"));
      oneKey.appendChild(copyButton(macInstall(install, server.Secret || ""), "apple"));
      row.appendChild(oneKey);
      var note = document.createElement("td");
      note.setAttribute("data-label", beaconT("Note"));
      if (server.Note) {
        var noteButton = document.createElement("button");
        noteButton.type = "button";
        noteButton.className = "ui icon green mini button";
        noteButton.title = server.Note;
        noteButton.onclick = function () { addOrEditServer(server); };
        var noteIcon = document.createElement("i");
        noteIcon.className = "sticky note icon";
        noteButton.appendChild(noteIcon);
        note.appendChild(noteButton);
      }
      row.appendChild(note);
      var pub = document.createElement("td");
      pub.setAttribute("data-label", beaconT("PublicNote"));
      var pubButton = document.createElement("button");
      pubButton.type = "button";
      pubButton.className = "ui icon green mini button";
      pubButton.title = server.PublicNote || "";
      pubButton.onclick = function () { PublicNoteEditor.open({ server: server, saveDirect: true }); };
      var pubIcon = document.createElement("i");
      pubIcon.className = "sticky edit icon";
      pubButton.appendChild(pubIcon);
      pub.appendChild(pubButton);
      row.appendChild(pub);
      var billingBtn = iconButton("calendar alternate outline", function () { editServerBilling(server); });
      billingBtn.title = beaconT("ServerBillingInfo");
      row.appendChild(actionCell(beaconT("Administration"), [
        iconButton("terminal", function () { connectToServer(server.ID); }),
        billingBtn,
        iconButton("edit", function () { addOrEditServer(server); }),
        iconButton("trash alternate outline", confirmDelete("DeleteServer", "ConfirmToDeleteServer", "/api/server/" + server.ID))
      ]));
      var terminalButton = row.querySelector(".terminal.icon");
      if (terminalButton) terminalButton.parentNode.setAttribute("onclick", "connectToServer(" + Number(server.ID) + ")");
      tbody.appendChild(row);
    });
    var command = document.getElementById("server-install-command");
    if (!command) return;
    command.textContent = "";
    if (!install.grpcHost) {
      command.textContent = beaconT("NoDomainAlert");
      return;
    }
    command.appendChild(document.createTextNode("curl -L https://raw.githubusercontent.com/railzen/beacon/main/script/beacon.sh -o beacon.sh && chmod +x beacon.sh && ./beacon.sh install_agent "));
    ["command", "command", "command hostSecret"].forEach(function (className, index) {
      var code = document.createElement("code");
      code.className = className;
      code.textContent = index === 0 ? install.grpcHost : (index === 1 ? String(install.effectivePort) : "");
      command.appendChild(code);
      command.appendChild(document.createTextNode(" "));
    });
    if (install.tls) {
      var tls = document.createElement("code");
      tls.className = "command";
      tls.textContent = "--tls";
      command.appendChild(tls);
      command.appendChild(document.createTextNode(" "));
    }
    if (install.disableCommandExecute) {
      var disable = document.createElement("code");
      disable.className = "command";
      disable.textContent = "--disable-command-execute";
      command.appendChild(disable);
    }
  };

  window.beaconRenderAdminMonitors = function () {
    beaconAttachGroupPicker("#monitorForm input[name=NotificationTag]", beaconGetNotificationGroups);
    var tbody = document.getElementById("monitor-rows");
    if (!tbody) return;
    tbody.textContent = "";
    (beaconAPI("/api/admin/monitors").monitors || []).forEach(function (monitor) {
      var type = monitor.Type === 1 ? beaconT("SSLCertificate") : (monitor.Type === 2 ? "ICMP Ping" : beaconT("TCPPort"));
      var row = document.createElement("tr");
      row.className = "dashboard-mobile-detail-row";
      [monitor.ID, monitor.Name].forEach(function (value, index) {
        row.appendChild(td(value, index === 0 ? "ID" : beaconT("Name")));
      });
      var target = td(monitor.Target, beaconT("Target"), "dashboard-mobile-wide");
      row.appendChild(target);
      row.appendChild(td(monitor.Cover === 0 ? beaconT("CoverAll") : beaconT("IgnoreAll"), beaconT("Coverage")));
      row.appendChild(td(monitor.SkipServersRaw, beaconT("SpecificServers")));
      row.appendChild(td(type, beaconT("Type")));
      row.appendChild(td(monitor.Duration + " " + beaconT("Seconds"), beaconT("Duration")));
      row.appendChild(td(monitor.NotificationTag, beaconT("NotificationMethodGroup")));
      row.appendChild(td(monitor.Notify, beaconT("FailureNotification")));
      row.appendChild(td(monitor.LatencyNotify, beaconT("LatencyNotification")));
      row.appendChild(td(monitor.EnableTriggerTask, beaconT("EnableTriggerTask")));
      row.appendChild(td(monitor.FailTriggerTasksRaw, beaconT("FailTriggerTasks")));
      row.appendChild(td(monitor.RecoverTriggerTasksRaw, beaconT("RecoverTriggerTasks")));
      row.appendChild(td(!monitor.Disabled, beaconT("Enable")));
      row.appendChild(actionCell(beaconT("Administration"), [
        iconButton("edit", function () { addOrEditMonitor(monitor); }),
        iconButton("trash alternate outline", confirmDelete("DeleteService", "ConfirmToDeleteThisService", "/api/monitor/" + monitor.ID))
      ]));
      tbody.appendChild(row);
    });
  };

  window.beaconRenderAdminCrons = function () {
    beaconAttachGroupPicker("#cronForm input[name=NotificationTag]", beaconGetNotificationGroups);
    var tbody = document.getElementById("cron-rows");
    if (!tbody) return;
    tbody.textContent = "";
    (beaconAPI("/api/admin/crons").crons || []).forEach(function (item) {
      var cron = item.cron;
      var cover = cron.Cover === 0 ? beaconT("IgnoreAll") : (cron.Cover === 1 ? beaconT("CoverAll") : beaconT("ByTrigger"));
      var row = document.createElement("tr");
      row.className = "dashboard-mobile-detail-row";
      row.appendChild(td(cron.ID, "ID"));
      row.appendChild(td(cron.Name, beaconT("Name")));
      row.appendChild(td(cron.TaskType === 0 ? beaconT("CronTask") : beaconT("TriggerTask"), beaconT("TaskType")));
      row.appendChild(td(cron.Scheduler, beaconT("Scheduler")));
      row.appendChild(td(cron.Command, beaconT("Command"), "dashboard-mobile-wide"));
      row.appendChild(td(cron.NotificationTag, beaconT("NotificationMethodGroup")));
      row.appendChild(td(cron.PushSuccessful, beaconT("PushSuccessfully")));
      row.appendChild(td(cover, beaconT("Coverage")));
      row.appendChild(td(cron.ServersRaw, beaconT("SpecificServers")));
      row.appendChild(td(item.lastExecutedText, beaconT("LastExecution")));
      row.appendChild(td(cron.LastResult, beaconT("LastResult")));
      row.appendChild(actionCell(beaconT("Administration"), [
        iconButton("play", function () { manualTrigger(this, cron.ID); }.bind(null)),
        iconButton("edit", function () { addOrEditCron(cron); }),
        iconButton("trash alternate outline", confirmDelete("DeleteScheduledTask", "ConfirmToDeleteThisScheduledTask", "/api/cron/" + cron.ID))
      ]));
      var play = row.querySelector(".play.icon").parentNode;
      play.onclick = function () { manualTrigger(play, cron.ID); };
      tbody.appendChild(row);
    });
  };

  function alertRow(view, type, titleKey, messageKey) {
    var rule = view.rule;
    var row = document.createElement("tr");
    row.className = "dashboard-mobile-detail-row";
    row.appendChild(td(rule.ID, "ID"));
    row.appendChild(td(rule.Name, beaconT("Name")));
    row.appendChild(td(beaconT(type === 0 ? "StandardAlert" : (type === 1 ? "ExpirationAlert" : "SubscriptionExpirationAlert")), beaconT("AlertType")));
    row.appendChild(td(rule.NotificationTag, beaconT("NotificationMethodGroup")));
    var mode = type === 0
      ? (rule.TriggerMode === 0 ? beaconT("ModeAlwaysTrigger") : beaconT("ModeOnetimeTrigger"))
      : (view.daily ? beaconT("ExpirationReminderDaily") : beaconT("ExpirationReminderExactDay"));
    row.appendChild(td(mode, beaconT("NotificationTriggerMode")));
    var rules = type === 0
      ? rule.RulesRaw
      : beaconT("AdvanceReminderDays") + ": " + view.advance + "; " + (view.cover === 1 ? beaconT("IgnoreAll") : beaconT("CoverAll")) + "; " + (view.serverIds || "");
    row.appendChild(td(rules, beaconT("Rules"), "dashboard-mobile-wide"));
    row.appendChild(td(type === 0 ? rule.FailTriggerTasksRaw : "-", beaconT("FailTriggerTasks")));
    row.appendChild(td(type === 0 ? rule.RecoverTriggerTasksRaw : "-", beaconT("RecoverTriggerTasks")));
    row.appendChild(td(goBool(rule.Enable), beaconT("Enable")));
    row.appendChild(actionCell(beaconT("Administration"), [
      iconButton("edit", function () { addOrEditAlertRule(rule, type); }),
      iconButton("trash alternate outline", confirmDelete(titleKey, messageKey, "/api/alert-rule/" + rule.ID))
    ]));
    return row;
  }

  window.beaconRenderAdminNotifications = function () {
    var data = beaconAPI("/api/admin/notifications");
    window.BEACON_NOTIFICATION_GROUPS = uniqueSortedGroups((data.notifications || []).map(function (item) { return item.Tag; }));
    beaconAttachGroupPicker("#notificationForm input[name=Tag]", beaconGetNotificationGroups);
    beaconAttachGroupPicker("#ruleForm input[name=NotificationTag]", beaconGetNotificationGroups);
    var notes = document.getElementById("notification-rows");
    if (notes) {
      notes.textContent = "";
      (data.notifications || []).forEach(function (item) {
        var target = item.Type === 1 ? item.TelegramChatID : (item.Type === 2 ? item.EmailTo : item.URL);
        var kind = item.Type === 1 ? "Telegram" : (item.Type === 2 ? "Email" : "Webhook");
        var row = document.createElement("tr");
        row.className = "dashboard-mobile-detail-row";
        row.appendChild(td(item.ID, "ID"));
        row.appendChild(td(item.Name, beaconT("Name")));
        row.appendChild(td(item.Tag, beaconT("Tag")));
        row.appendChild(td(kind, beaconT("NotificationMethodType")));
        row.appendChild(td(target, beaconT("NotificationTarget"), "dashboard-mobile-wide"));
        row.appendChild(td(item.Type === 0 ? goBool(item.VerifySSL) : "-", beaconT("VerifySSL")));
        row.appendChild(actionCell(beaconT("Administration"), [
          iconButton("edit", function () { addOrEditNotification(item); }),
          iconButton("trash alternate outline", confirmDelete("DeleteNotificationMethod", "ConfirmToDeleteThisNotificationMethod", "/api/notification/" + item.ID))
        ]));
        notes.appendChild(row);
      });
    }
    var rules = document.getElementById("alertRuleRows");
    if (!rules) return;
    rules.textContent = "";
    (data.alertRules || []).forEach(function (view) {
      rules.appendChild(alertRow(view, 0, "DeleteNotificationMethod", "ConfirmToDeleteThisNotificationMethod"));
    });
    (data.expirationRules || []).forEach(function (view) {
      rules.appendChild(alertRow(view, 1, "DeleteExpirationReminderRule", "ConfirmDeleteExpirationReminderRule"));
    });
    (data.subscriptionExpirationRules || []).forEach(function (view) {
      rules.appendChild(alertRow(view, 2, "DeleteSubscriptionReminderRule", "ConfirmDeleteSubscriptionReminderRule"));
    });
  };

  window.beaconRenderAdminDDNS = function () {
    var data = beaconAPI("/api/admin/ddns");
    var select = document.getElementById("providerSelect");
    if (select) {
      select.textContent = "";
      (data.providerList || []).forEach(function (provider) {
        var option = document.createElement("option");
        option.value = provider.ID;
        option.textContent = provider.Name;
        select.appendChild(option);
      });
    }
    var tbody = document.getElementById("ddns-rows");
    if (!tbody) return;
    tbody.textContent = "";
    (data.ddns || []).forEach(function (item) {
      var profile = item.profile;
      var row = document.createElement("tr");
      row.className = "dashboard-mobile-detail-row";
      row.appendChild(td(profile.ID, "ID"));
      row.appendChild(td(profile.Name, beaconT("Name")));
      row.appendChild(td(goBool(profile.EnableIPv4), beaconT("EnableIPv4")));
      row.appendChild(td(goBool(profile.EnableIPv6), beaconT("EnableIPv6")));
      row.appendChild(td(item.provider || "", beaconT("DDNSProvider")));
      row.appendChild(td(profile.DomainsRaw, beaconT("DDNSDomain"), "dashboard-mobile-wide"));
      row.appendChild(td(profile.MaxRetries, beaconT("MaxRetries")));
      row.appendChild(actionCell(beaconT("Administration"), [
        iconButton("edit", function () { addOrEditDDNS(profile); }),
        iconButton("trash alternate outline", function () {
          showConfirm("确定删除DDNS配置？", "确认删除", deleteRequest, "/api/ddns/" + profile.ID);
        })
      ]));
      tbody.appendChild(row);
    });
  };

  window.beaconRenderAdminNAT = function () {
    var tbody = document.getElementById("nat-rows");
    if (!tbody) return;
    tbody.textContent = "";
    (beaconAPI("/api/admin/nat").nat || []).forEach(function (item) {
      var row = document.createElement("tr");
      row.className = "dashboard-mobile-detail-row";
      row.appendChild(td(item.ID, "ID"));
      row.appendChild(td(item.Name, beaconT("Name")));
      row.appendChild(td(item.ServerID, "Agent ID"));
      row.appendChild(td(item.Host, beaconT("LocalService"), "dashboard-mobile-wide"));
      row.appendChild(td(item.Domain, beaconT("BindHostname"), "dashboard-mobile-wide"));
      row.appendChild(actionCell(beaconT("Administration"), [
        iconButton("edit", function () { addOrEditNAT(item); }),
        iconButton("trash alternate outline", function () {
          showConfirm("确定删除NAT隧道？", "确认删除", deleteRequest, "/api/nat/" + item.ID);
        })
      ]));
      tbody.appendChild(row);
    });
  };

  window.beaconRenderAdminTokens = function () {
    var tbody = document.getElementById("api-token-rows");
    if (!tbody) return;
    tbody.textContent = "";
    (beaconAPI("/api/token") || []).forEach(function (item) {
      var row = document.createElement("tr");
      row.appendChild(td(item.token, beaconT("Token")));
      row.appendChild(td(item.note, beaconT("Note")));
      row.appendChild(actionCell("", [
        iconButton("trash alternate outline", confirmDelete("DeleteToken", "ConfirmToDeleteThisToken", "/api/token/" + item.token))
      ]));
      tbody.appendChild(row);
    });
  };

  function remainingClass(row) {
    if (!row.enabled) return "subscription-days-disabled";
    if (row.lifetime) return "subscription-days-lifetime";
    if (!row.hasEndDate) return "";
    if (row.remainingDays < 0) return "subscription-days-expired";
    if (row.remainingDays <= 3) return "subscription-days-danger";
    if (row.remainingDays <= 7) return "subscription-days-warning";
    return "";
  }

  window.beaconRenderSubscriptions = function () {
    var tbody = document.getElementById("subscription-rows");
    if (!tbody) return;
    var data = beaconAPI("/api/admin/subscriptions");
    var rows = data.subscriptions || [];
    window.BEACON_SUBSCRIPTION_GROUPS = uniqueSortedGroups(rows.map(function (row) { return row.group; }));
    beaconAttachGroupPicker("#subscriptionForm input[name=Group]", function () { return window.BEACON_SUBSCRIPTION_GROUPS || []; });
    var priceHeader = document.getElementById("subscription-price-header");
    var priceLabel = document.getElementById("subscription-price-label");
    if (priceLabel) priceLabel.textContent = data.showMonthlyPrice ? beaconT("PriceMonthly") : beaconT("Price");
    if (priceHeader && data.enableCurrencyConversion) priceHeader.classList.add("subscription-price-header");
    var sort = document.getElementById("subscriptionPriceSort");
    if (sort) sort.hidden = !data.enableCurrencyConversion;
    window.BEACON_SUBSCRIPTION = {
      baseCurrency: data.baseCurrency || "",
      currencies: data.currencies || []
    };
    beaconFillSubscriptionCurrencies();
    var hasNotes = rows.some(function (row) { return row.note; });
    var noteHeader = document.getElementById("subscription-note-header");
    if (noteHeader) noteHeader.hidden = !hasNotes;
    tbody.textContent = "";
    rows.forEach(function (row) {
      var tr = document.createElement("tr");
      tr.className = "subscription-row";
      tr.dataset.subscriptionGroup = row.group || "";
      tr.dataset.enabled = row.enabled ? "1" : "0";
      tr.dataset.lifetime = row.lifetime ? "1" : "0";
      tr.dataset.hasEnd = row.hasEndDate ? "1" : "0";
      tr.dataset.remainingDays = row.remainingDays == null ? "" : String(row.remainingDays);
      tr.dataset.hasCost = row.hasCost ? "1" : "0";
      tr.dataset.monthlyCost = row.monthlyCost == null ? "" : String(row.monthlyCost);
      tr.dataset.yearlyCost = row.yearlyCost == null ? "" : String(row.yearlyCost);
      tr.dataset.costCurrency = row.costCurrency || "";
      tr.dataset.displayAmount = row.displayAmount || "";
      tr.dataset.originalPrice = row.price || "";
      tr.dataset.originalCurrency = row.currency || "";
      var select = document.createElement("td");
      select.className = "subscription-select-column";
      select.setAttribute("data-label", beaconT("SelectAll"));
      if (row.manual) {
        var box = document.createElement("input");
        box.type = "checkbox";
        box.className = "beacon-subscriptions";
        box.value = row.id;
        select.appendChild(box);
      } else {
        select.textContent = "-";
      }
      tr.appendChild(select);
      tr.appendChild(td(row.manual ? row.id + "(" + row.displayIndex + ")" : "S" + row.id, "ID"));
      tr.appendChild(td(row.name, beaconT("Name")));
      tr.appendChild(td(row.group, beaconT("SubscriptionGroup")));
      tr.appendChild(td(row.endDate || "-", beaconT("SubscriptionEndDate")));
      var days = td("", beaconT("RemainingDays"), remainingClass(row));
      days.textContent = !row.enabled ? beaconT("Disabled") : (row.lifetime ? beaconT("Lifetime") : (row.hasEndDate ? (row.remainingDays < 0 ? beaconT("Expired") : String(row.remainingDays)) : "-"));
      tr.appendChild(days);
      var price = document.createElement("td");
      price.setAttribute("data-label", data.showMonthlyPrice ? beaconT("PriceMonthly") : beaconT("Price"));
      if (!row.enabled) price.className = "subscription-price-disabled";
      if (row.displayAmount) {
        price.appendChild(document.createTextNode(row.displayAmount + (row.displayUnit ? " " + row.displayUnit : "")));
        if (row.originalAmount) {
          price.appendChild(document.createTextNode(" "));
          var original = document.createElement("span");
          original.className = "subscription-original-price";
          original.textContent = "(" + row.originalAmount + (row.originalUnit ? " " + row.originalUnit : "") + ")";
          price.appendChild(original);
        }
      } else if (row.price) {
        price.appendChild(document.createTextNode(row.price + (row.currency ? " " + row.currency : "")));
      } else {
        price.appendChild(document.createTextNode("-"));
      }
      if (row.costReason) {
        var hint = document.createElement("span");
        hint.className = "subscription-cost-hint";
        hint.setAttribute("data-tooltip", beaconT(row.costReason));
        hint.setAttribute("data-position", "top center");
        var mark = document.createElement("i");
        mark.className = "exclamation circle icon";
        hint.appendChild(mark);
        price.appendChild(document.createTextNode(" "));
        price.appendChild(hint);
      }
      tr.appendChild(price);
      tr.appendChild(td(row.priceUnitKey ? beaconT(row.priceUnitKey) : (row.priceUnitLabel || "-"), beaconT("PriceUnit")));
      if (hasNotes) {
        var note = td(row.note || "-", beaconT("Note"));
        if (row.note) {
          note.textContent = "";
          var span = document.createElement("span");
          span.className = "subscription-note";
          span.title = row.note;
          span.textContent = row.note;
          note.appendChild(span);
        }
        tr.appendChild(note);
      }
      var admin = document.createElement("td");
      admin.setAttribute("data-label", beaconT("Administration"));
      var buttons = document.createElement("div");
      buttons.className = "ui mini icon buttons";
      var edit = document.createElement("button");
      edit.type = "button";
      edit.className = "ui button";
      edit.appendChild(Object.assign(document.createElement("i"), { className: "edit icon" }));
      if (row.server) {
        edit.title = beaconT("ServerBillingInfo");
        edit.onclick = function () { editServerBilling(row.serverData); };
      } else {
        edit.onclick = function () { addOrEditSubscription(row.form); };
      }
      buttons.appendChild(edit);
      if (row.link) {
        var link = document.createElement("a");
        link.className = "ui button";
        link.href = row.link;
        link.target = "_blank";
        link.rel = "noopener noreferrer";
        link.title = beaconT("OpenLink");
        link.appendChild(Object.assign(document.createElement("i"), { className: "linkify icon" }));
        buttons.appendChild(link);
      }
      if (row.manual) {
        buttons.appendChild(iconButton("trash alternate outline", confirmDelete("DeleteSubscription", "ConfirmDeleteSubscription", "/api/subscription/" + row.id)));
      }
      admin.appendChild(buttons);
      tr.appendChild(admin);
      tbody.appendChild(tr);
    });
  };

  var LOG_PAGE_SIZE = 20;
  var LOG_TYPE_KEYS = { auth: "LogTypeAuth", security: "LogTypeSecurity", config: "LogTypeConfig", event: "LogTypeEvent" };

  function pad2(n) {
    return n < 10 ? "0" + n : String(n);
  }

  function logTime(value) {
    var d = new Date(value);
    if (isNaN(d.getTime())) return value || "";
    return d.getFullYear() + "/" + pad2(d.getMonth() + 1) + "/" + pad2(d.getDate()) + " " +
      pad2(d.getHours()) + ":" + pad2(d.getMinutes()) + ":" + pad2(d.getSeconds());
  }

  function loadLogs(type, page) {
    var query = "/api/log?limit=" + LOG_PAGE_SIZE + "&type=" + encodeURIComponent(type);
    var res = beaconAPI(query + "&page=" + page);
    var totalPages = Math.max(Math.ceil((res.total || 0) / LOG_PAGE_SIZE), 1);
    // /api/log 不会把超出范围的页码收回到末页，这里补上，和原来的页面行为一致。
    if (page > totalPages) {
      page = totalPages;
      res = beaconAPI(query + "&page=" + page);
    }
    return {
      logs: (res.logs || []).map(function (item) {
        return {
          time: logTime(item.CreatedAt),
          type: item.type,
          typeKey: LOG_TYPE_KEYS[item.type] || "",
          action: item.action,
          detail: item.detail,
          ip: item.ip
        };
      }),
      total: res.total || 0,
      filterType: type,
      page: page,
      totalPages: totalPages,
      pageSize: LOG_PAGE_SIZE,
      hasPrev: page > 1,
      hasNext: page < totalPages,
      prevPage: page - 1,
      nextPage: page + 1
    };
  }

  window.beaconRenderLogs = function () {
    var params = new URLSearchParams(location.search);
    var type = params.get("type") || "all";
    var page = Math.max(parseInt(params.get("page"), 10) || 1, 1);
    var data = loadLogs(type, page);
    var count = document.querySelector(".nb-log-count");
    if (count) count.textContent = beaconT("LogRecordCount") + ": " + data.total;
    document.querySelectorAll(".nb-log-filter-buttons a").forEach(function (link) {
      var wanted = new URL(link.href, location.origin).searchParams.get("type") || "all";
      link.classList.toggle("active", wanted === data.filterType);
    });
    var empty = document.getElementById("beacon-log-empty");
    var tableWrap = document.getElementById("beacon-log-table");
    var cards = document.getElementById("beacon-log-cards");
    var none = !data.logs || data.logs.length === 0;
    if (empty) empty.hidden = !none;
    if (tableWrap) tableWrap.hidden = none;
    if (cards) cards.hidden = none;
    var start = (data.page - 1) * data.pageSize + 1;
    var tbody = document.querySelector(".nb-log-table tbody");
    if (tbody) {
      tbody.textContent = "";
      (data.logs || []).forEach(function (item, index) {
        var row = document.createElement("tr");
        var seq = td(String(start + index), beaconT("LogSequence"), "nb-log-seq");
        row.appendChild(seq);
        row.appendChild(td(item.time, beaconT("LogTime")));
        row.appendChild(td(item.typeKey ? beaconT(item.typeKey) : item.type, beaconT("LogType")));
        row.appendChild(td(item.action, beaconT("LogAction")));
        row.appendChild(td(item.detail, beaconT("LogDetail")));
        row.appendChild(td(item.ip, "IP"));
        tbody.appendChild(row);
      });
    }
    if (cards) {
      cards.textContent = "";
      (data.logs || []).forEach(function (item, index) {
        var card = document.createElement("div");
        card.className = "ui segment nb-log-card";
        var head = document.createElement("div");
        head.className = "nb-log-card-head";
        var seq = document.createElement("span");
        seq.className = "ui mini label nb-log-card-seq";
        seq.textContent = beaconT("LogSequence") + " " + (start + index);
        var kind = document.createElement("span");
        kind.className = "ui mini label";
        kind.textContent = item.typeKey ? beaconT(item.typeKey) : item.type;
        var time = document.createElement("span");
        time.className = "nb-log-card-time";
        time.textContent = item.time;
        head.appendChild(seq);
        head.appendChild(kind);
        head.appendChild(time);
        var action = document.createElement("div");
        action.className = "nb-log-card-action";
        action.textContent = item.action || "";
        var detail = document.createElement("div");
        detail.className = "nb-log-card-detail";
        detail.textContent = item.detail || "";
        card.appendChild(head);
        card.appendChild(action);
        card.appendChild(detail);
        if (item.ip) {
          var ip = document.createElement("div");
          ip.className = "nb-log-card-ip";
          ip.textContent = "IP: " + item.ip;
          card.appendChild(ip);
        }
        cards.appendChild(card);
      });
    }
    var pager = document.getElementById("beacon-log-pager");
    if (!pager) return;
    pager.hidden = data.totalPages <= 1;
    pager.innerHTML = "";
    var menu = document.createElement("div");
    menu.className = "ui pagination menu";
    function pageItem(enabled, href, icon, text, iconAfter) {
      var node = document.createElement(enabled ? "a" : "div");
      node.className = enabled ? "item" : "disabled item";
      if (enabled) node.href = href;
      if (!iconAfter && icon) {
        var i = document.createElement("i");
        i.className = icon;
        node.appendChild(i);
      }
      if (text) {
        var span = document.createElement("span");
        span.className = "nb-log-page-text";
        span.textContent = text;
        node.appendChild(span);
      }
      if (iconAfter && icon) {
        var j = document.createElement("i");
        j.className = icon;
        node.appendChild(j);
      }
      return node;
    }
    var query = "type=" + encodeURIComponent(data.filterType);
    menu.appendChild(pageItem(data.hasPrev, "/log?" + query + "&page=" + data.prevPage, "left chevron icon", beaconT("LogPrevPage"), false));
    var info = document.createElement("div");
    info.className = "active item nb-log-page-info";
    info.textContent = beaconT("LogPageInfo", { Page: String(data.page), TotalPages: String(data.totalPages) });
    menu.appendChild(info);
    menu.appendChild(pageItem(data.hasNext, "/log?" + query + "&page=" + data.nextPage, "right chevron icon", beaconT("LogNextPage"), true));
    pager.appendChild(menu);
  };

  function orderedCurrencies(list) {
    var preferred = ["CNY", "USD", "EUR"];
    return (list || []).slice().sort(function (a, b) {
      var ai = preferred.indexOf(a.Code);
      var bi = preferred.indexOf(b.Code);
      if (ai === -1) ai = 99;
      if (bi === -1) bi = 99;
      if (ai !== bi) return ai - bi;
      return String(a.Code).localeCompare(String(b.Code));
    });
  }

  window.beaconFillSubscriptionCurrencies = function () {
    var meta = window.BEACON_SUBSCRIPTION;
    if (!meta) return;
    var selects = document.querySelectorAll("#subscriptionForm select[name=Currency], #serverBillingForm select[name=Currency]");
    if (!selects || !selects.length) return;
    var entries = orderedCurrencies(meta.currencies).map(function (item) {
      return { value: item.Code, label: item.Code + " - " + item.Name };
    });
    selects.forEach(function (select) {
      fillSelect(select, entries, meta.baseCurrency);
    });
  };

  function fillSelect(select, entries, selected) {
    if (!select) return;
    select.textContent = "";
    entries.forEach(function (entry) {
      var option = document.createElement("option");
      option.value = entry.value;
      option.textContent = entry.label;
      if (String(entry.value) === String(selected)) option.selected = true;
      select.appendChild(option);
    });
  }

  function mapEntries(source) {
    return Object.keys(source || {}).map(function (key) {
      return { value: key, label: source[key] };
    });
  }

  window.beaconFillSettings = function () {
    var settings = beaconAPI("/api/admin/settings");
    window.BEACON_SETTINGS = settings;
    var form = document.getElementById("settingForm");
    if (!form) return settings;
    function setValue(name, value) {
      var field = form.querySelector("[name='" + name + "']");
      if (field) field.value = value == null ? "" : value;
    }
    setValue("Title", settings.brand);
    setValue("Admin", settings.admin);
    setValue("Password", settings.hasAdminPassword ? "********" : "");
    setValue("ViewPassword", settings.viewPassword);
    setValue("GRPCDiscoverKey", settings.discoverKey);
    setValue("GRPCHost", settings.grpcHost);
    setValue("CustomNameservers", settings.dnsServers);
    setValue("CustomCode", settings.customCode);
    setValue("CustomCodeDashboard", settings.customCodeDashboard);
    setValue("IgnoredIPNotification", settings.ignoredIPNotification);
    setValue("IPChangeNotificationTag", settings.ipChangeNotificationTag);
    beaconAttachGroupPicker("#settingForm input[name=IPChangeNotificationTag]", beaconGetNotificationGroups);
    setValue("CurrencyAPIKey", settings.hasCurrencyAPIKey ? "********" : "");
    fillSelect(form.querySelector("[name=Theme]"), mapEntries(settings.themes), settings.theme);
    fillSelect(form.querySelector("[name=DashboardTheme]"), mapEntries(settings.dashboardThemes), settings.dashboardTheme);
    fillSelect(form.querySelector("[name=Language]"), mapEntries(settings.languages), settings.language);
    var currencies = orderedCurrencies(settings.currencies);
    fillSelect(form.querySelector("[name=BaseCurrency]"), currencies.map(function (item) {
      return { value: item.Code, label: item.Code + " - " + item.Name };
    }), settings.baseCurrency);
    setValue("CurrencyProvider", settings.currencyProvider);
    setValue("Cover", settings.cover);
    var status = document.querySelector(".nb-geoip-status");
    if (status) {
      status.classList.remove("nb-geoip-status-pending", "nb-geoip-status-off");
      status.textContent = "";
      var icon = document.createElement("i");
      icon.className = "globe icon";
      var text = document.createElement("span");
      text.className = "nb-geoip-status-text";
      if (settings.geoIPDownloaded) {
        text.textContent = beaconT("GeoIPLastUpdated") + " " + settings.geoIPUpdatedAt;
      } else if (settings.useExternalGeoIP) {
        status.classList.add("nb-geoip-status-pending");
        icon.classList.add("nb-geoip-icon-warn");
        text.textContent = beaconT("GeoIPNotDownloaded");
      } else {
        status.classList.add("nb-geoip-status-off");
        text.textContent = beaconT("GeoIPDisabledHint");
      }
      status.appendChild(icon);
      status.appendChild(document.createTextNode(" "));
      status.appendChild(text);
    }
    var geoButton = document.getElementById("geoipUpdateBtn");
    if (geoButton) geoButton.textContent = settings.geoIPDownloaded ? beaconT("GeoIPUpdateBtn") : beaconT("GeoIPDownloadBtn");
    var rates = document.querySelector(".currency-rate-meta");
    if (rates) {
      rates.textContent = "";
      var updated = document.createElement("small");
      updated.textContent = beaconT("ExchangeRatesLastUpdated") + ": " + (settings.currencyRatesUpdatedAt || beaconT("ExchangeRatesNeverUpdated"));
      rates.appendChild(updated);
      if (settings.currencyUsageAvailable) {
        rates.appendChild(document.createTextNode(" "));
        var used = document.createElement("small");
        used.textContent = beaconT("MonthlyCurrencyAPIRequestsUsed") + ": " + settings.currencyUsageUsed + " / " + settings.currencyUsageLimit;
        rates.appendChild(used);
      }
    }
    var passkeyButton = document.getElementById("passkeyManageBtn");
    if (passkeyButton) {
      var key = passkeyButton.querySelector("i");
      if (key) key.className = (settings.passkeyCount ? "green " : "") + "key icon";
      var label = beaconT("Passkey");
      passkeyButton.childNodes.forEach(function (node) {
        if (node.nodeType !== 3 || !node.textContent.trim()) return;
        node.textContent = label + (settings.passkeyCount > 1 ? " (" + settings.passkeyCount + ")" : "");
      });
    }
    var list = document.querySelector(".passkey-list");
    if (list) {
      list.textContent = "";
      if (!settings.passkeys || !settings.passkeys.length) {
        var empty = document.createElement("div");
        empty.className = "passkey-empty";
        empty.textContent = beaconT("PasskeyEmpty");
        list.appendChild(empty);
      } else {
        settings.passkeys.forEach(function (item) {
          var row = document.createElement("div");
          row.className = "passkey-item";
          var main = document.createElement("div");
          main.className = "passkey-item-main";
          var name = document.createElement("div");
          name.className = "passkey-item-name";
          name.appendChild(Object.assign(document.createElement("i"), { className: "key icon" }));
          name.appendChild(document.createTextNode(item.Name || ""));
          var meta = document.createElement("div");
          meta.className = "passkey-item-meta";
          meta.textContent = (item.UserLogin || "") + " · " + (item.RPID || "") + (item.CurrentRP ? "" : " (" + beaconT("PasskeyOtherDomain") + ")") +
            " · " + beaconT("PasskeyAddedAt") + " " + (item.CreatedAt || "") +
            " · " + beaconT("PasskeyLastUsed") + " " + (item.LastUsedAt || beaconT("PasskeyNeverUsed"));
          main.appendChild(name);
          main.appendChild(meta);
          var del = document.createElement("button");
          del.type = "button";
          del.className = "ui small basic button passkey-delete-btn";
          del.dataset.id = item.ID;
          del.dataset.name = item.Name || "";
          del.textContent = beaconT("PasskeyDelete");
          row.appendChild(main);
          row.appendChild(del);
          list.appendChild(row);
        });
      }
    }
    document.querySelectorAll("[data-settings-flag]").forEach(function (el) {
      var key = el.getAttribute("data-settings-flag");
      var show = !!settings[key];
      if (key === "passkeyOrPassword") show = !!(settings.passwordLoginActive || settings.twoFactorEnabled);
      if (key === "passkeyRequireFactor") show = !(settings.passwordLoginActive || settings.twoFactorEnabled);
      if (key === "notTwoFactor") show = !settings.twoFactorEnabled;
      el.hidden = !show;
    });
    return settings;
  };

  window.beaconApplySettingsChecks = function () {
    var settings = window.BEACON_SETTINGS;
    if (!settings) return;
    var checks = [
      ["useExternalGeoIP", ".checkbox.use-external-geoip"],
      ["enableIPChangeNotification", ".checkbox.ip-change"],
      ["enablePlainIPInNotification", ".checkbox.plain-ip"],
      ["disableOauthLogin", ".checkbox.disable-oauth-login"],
      ["disablePasswordLogin", ".checkbox.disable-password-login"],
      ["disableSwitchTemplate", ".checkbox.disable-switch-template"],
      ["enableSubscription", ".checkbox.enable-subscription"],
      ["syncServerSubscription", ".checkbox.show-server-billing"],
      ["enableCurrencyConversion", ".checkbox.enable-currency-conversion"],
      ["showMonthlyPrice", ".checkbox.show-monthly-price"]
    ];
    checks.forEach(function (item) {
      if (settings[item[0]]) $(item[1]).checkbox("set checked");
    });
  };

  function uniqueSortedGroups(list) {
    var seen = Object.create(null);
    var out = [];
    (list || []).forEach(function (raw) {
      var val = String(raw == null ? "" : raw).trim();
      if (!val || seen[val]) return;
      seen[val] = true;
      out.push(val);
    });
    return out.sort(function (a, b) { return a.localeCompare(b); });
  }

  function beaconGetNotificationGroups() {
    if (Array.isArray(window.BEACON_NOTIFICATION_GROUPS)) {
      return window.BEACON_NOTIFICATION_GROUPS;
    }
    try {
      var data = beaconAPI("/api/admin/notifications");
      window.BEACON_NOTIFICATION_GROUPS = uniqueSortedGroups((data.notifications || []).map(function (item) { return item.Tag; }));
    } catch (err) {
      window.BEACON_NOTIFICATION_GROUPS = [];
    }
    return window.BEACON_NOTIFICATION_GROUPS;
  }

  function beaconAttachGroupPicker(selector, getOptions) {
    function mount() {
      var input = document.querySelector(selector);
      if (!input || typeof window.jQuery === "undefined") return;
      var $input = window.jQuery(input);
      if ($input.data("beaconGroupPickerAttached")) {
        $input.data("beaconGroupPickerGetter", getOptions);
        return;
      }
      $input.data("beaconGroupPickerAttached", true);
      $input.data("beaconGroupPickerGetter", getOptions);

      var wrapper = document.createElement("div");
      wrapper.className = "ui action input beacon-group-picker";
      input.parentNode.insertBefore(wrapper, input);
      wrapper.appendChild(input);

      var btn = document.createElement("div");
      btn.className = "ui icon top right pointing dropdown button beacon-group-picker-btn";
      btn.setAttribute("tabindex", "0");
      var icon = document.createElement("i");
      icon.className = "angle down icon";
      var menu = document.createElement("div");
      menu.className = "menu";
      btn.appendChild(icon);
      btn.appendChild(menu);
      wrapper.appendChild(btn);

      var $btn = window.jQuery(btn);
      function rebuildMenu() {
        var getter = $input.data("beaconGroupPickerGetter");
        var options = typeof getter === "function" ? uniqueSortedGroups(getter()) : [];
        var current = String(input.value || "").trim();
        menu.textContent = "";
        if (!options.length) {
          var empty = document.createElement("div");
          empty.className = "disabled item";
          empty.textContent = "-";
          menu.appendChild(empty);
          return;
        }
        options.forEach(function (opt) {
          var item = document.createElement("div");
          item.className = "item" + (opt === current ? " active selected" : "");
          item.textContent = opt;
          item.addEventListener("click", function (e) {
            e.preventDefault();
            e.stopPropagation();
            if (input.disabled || input.readOnly) return;
            input.value = opt;
            input.dispatchEvent(new Event("input", { bubbles: true }));
            input.dispatchEvent(new Event("change", { bubbles: true }));
            $btn.dropdown("hide");
          });
          menu.appendChild(item);
        });
      }

      $btn.dropdown({
        action: "nothing",
        onShow: function () {
          if (input.disabled || input.readOnly) return false;
          rebuildMenu();
        }
      });
    }

    if (document.readyState === "loading" || typeof window.jQuery === "undefined" || !document.querySelector(selector)) {
      window.addEventListener("load", mount);
    } else {
      mount();
    }
  }
  window.beaconAttachGroupPicker = beaconAttachGroupPicker;

  function setAdminFlag(el, show) {
    if (el.tagName === "OPTION") {
      if (show) el.hidden = false;
      else if (el.parentNode) el.parentNode.removeChild(el);
      return;
    }
    el.hidden = !show;
  }

  function applyAdminFlags() {
    if (!window.BEACON || !window.BEACON.admin || !document.querySelector("[data-admin-flag]")) return;
    document.querySelectorAll("[data-admin-flag='enableSubscription']").forEach(function (el) {
      setAdminFlag(el, !!window.BEACON.enableSubscription);
    });
    var install;
    try { install = beaconAPI("/api/admin/install"); } catch (err) { return; }
    document.querySelectorAll("[data-admin-flag]").forEach(function (el) {
      if (el.getAttribute("data-admin-flag") === "enableSubscription") return;
      var flag = el.getAttribute("data-admin-flag");
      var show = flag === "twoFactorAndPasskey" ? !!(install.twoFactor && install.passkey) : !!install[flag];
      setAdminFlag(el, show);
    });
  }
  window.applyAdminFlags = applyAdminFlags;

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", applyAdminFlags);
  else applyAdminFlags();
})();
