(function () {
  var MARK = /\[\[i18n:([A-Za-z0-9_]+)\]\]/g;
  var messages = {};
  window.BEACON = window.BEACON || {};
  window.beaconAPI = beaconAPI;
  window.beaconAPI.cache = {};

  function beaconJSON(url) {
    var xhr = new XMLHttpRequest();
    xhr.open("GET", url, false);
    xhr.withCredentials = true;
    xhr.send(null);
    var data = {};
    try {
      data = JSON.parse(xhr.responseText || "{}");
    } catch (err) {
      throw new Error("Response is not JSON");
    }
    if (xhr.status < 200 || xhr.status >= 300) {
      throw new Error((data && data.message) || ("HTTP " + xhr.status));
    }
    return data;
  }

  function beaconAPI(url) {
    if (window.beaconAPI.cache[url]) {
      return window.beaconAPI.cache[url];
    }
    var data = beaconJSON(url);
    // 旧接口 /api/token 成功时 code 为 0，其余接口为 200。
    if (data && typeof data.code === "number" && data.code !== 200 && data.code !== 0) {
      throw new Error(data.message || "request failed");
    }
    var result = data && typeof data.code === "number" && data.result !== undefined ? data.result : data;
    window.beaconAPI.cache[url] = result;
    return result;
  }
  window.beaconAPI = beaconAPI;
  window.beaconAPI.cache = {};

  function chooseLanguage(meta) {
    var list = (meta && meta.languages) || [];
    function known(code) {
      for (var i = 0; i < list.length; i++) {
        if (list[i].code === code) return true;
      }
      return false;
    }
    var query = "";
    try {
      query = new URLSearchParams(location.search).get("lang") || "";
    } catch (err) {
      query = "";
    }
    var saved = "";
    try {
      saved = localStorage.getItem("beacon-lang") || "";
    } catch (err) {
      saved = "";
    }
    if (query && known(query)) {
      try { localStorage.setItem("beacon-lang", query); } catch (err) {}
      return query;
    }
    if (saved && known(saved)) return saved;
    if (meta && known(meta.site)) return meta.site;
    return (list[0] && list[0].code) || "zh-CN";
  }

  window.beaconT = function (id, data, count) {
    var entry = messages[id];
    var text = id;
    if (typeof entry === "string") {
      text = entry;
    } else if (entry) {
      if (count === 1 && entry.one) text = entry.one;
      else text = entry.other || entry.one || id;
    }
    if (data) {
      text = String(text).replace(/\{\{\.(\w+)\}\}/g, function (_, key) {
        return data[key] == null ? "" : String(data[key]);
      });
    }
    return text;
  };

  window.beaconTx = function (value) {
    if (typeof value !== "string" || value.indexOf("[[i18n:") === -1) return value;
    return value.replace(MARK, function (_, id) { return window.beaconT(id); });
  };

  function applyManifest() {
    var manifest = document.querySelector('link[rel="manifest"]');
    if (!manifest || !window.BEACON) return;
    manifest.href = window.BEACON.language === "zh-CN" ? "/static/manifest-zh-CN.json?v20240905" : "/static/manifest-en-US.json?v20240905";
  }

  function skipNode(node) {
    var tag = node.tagName;
    return tag === "SCRIPT" || tag === "STYLE" || tag === "TEXTAREA";
  }

  function applyNode(node) {
    if (!node) return;
    if (node.nodeType === 3) {
      if (node.nodeValue && node.nodeValue.indexOf("[[i18n:") !== -1) {
        node.nodeValue = window.beaconTx(node.nodeValue);
      }
      return;
    }
    if (node.nodeType === 9) {
      applyNode(node.documentElement);
      return;
    }
    if (node.nodeType === 11) {
      var fragmentKids = node.childNodes;
      for (var k = 0; k < fragmentKids.length; k++) applyNode(fragmentKids[k]);
      return;
    }
    if (node.nodeType !== 1 || skipNode(node)) return;
    if (node.hasAttribute("data-beacon-html") && node.innerHTML.indexOf("[[i18n:") !== -1) {
      node.innerHTML = window.beaconTx(node.innerHTML);
      return;
    }
    var attrs = node.attributes;
    for (var i = 0; i < attrs.length; i++) {
      if (attrs[i].name === "value") continue;
      if (attrs[i].value && attrs[i].value.indexOf("[[i18n:") !== -1) {
        attrs[i].value = window.beaconTx(attrs[i].value);
      }
    }
    if (node.tagName === "TEMPLATE" && node.content) applyNode(node.content);
    var children = node.childNodes;
    for (var j = 0; j < children.length; j++) applyNode(children[j]);
  }

  window.beaconPaintShell = function () {
    var boot = window.BEACON || {};
    document.querySelectorAll("[data-beacon-text]").forEach(function (el) {
      var key = el.getAttribute("data-beacon-text");
      if (boot[key] != null) el.textContent = boot[key];
    });
    document.querySelectorAll("[data-beacon-auth]").forEach(function (el) {
      var want = el.getAttribute("data-beacon-auth");
      var show = (want === "admin" && boot.admin) || (want === "guest" && !boot.admin);
      el.hidden = !show;
    });
    document.querySelectorAll("[data-beacon-flag]").forEach(function (el) {
      el.hidden = !boot[el.getAttribute("data-beacon-flag")];
    });
    document.querySelectorAll("[data-beacon-avatar]").forEach(function (img) {
      if (boot.admin && boot.admin.avatar) {
        img.src = boot.admin.avatar;
        img.hidden = false;
      } else {
        img.hidden = true;
      }
    });
    document.querySelectorAll("[data-beacon-avatar-fallback]").forEach(function (el) {
      el.hidden = !!(boot.admin && boot.admin.avatar);
    });
  };

  function applyDocumentTitle() {
    var title = document.querySelector("title");
    if (!title) return;
    var mode = title.getAttribute("data-beacon-title") || "";
    if (mode !== "page" && mode !== "prefix") return;
    if (title.getAttribute("data-beacon-title-ready") === "1") return;
    var brand = (window.BEACON && window.BEACON.brand) || "";
    var base = window.beaconTx(title.textContent).trim();
    var full = base && brand ? base + " - " + brand : (base || brand);
    document.title = full;
    if (window.BEACON) window.BEACON.pageTitle = full;
    title.setAttribute("data-beacon-title-ready", "1");
  }

  window.beaconApplyI18n = function (root) {
    applyNode(root || document.documentElement);
    applyDocumentTitle();
    window.beaconPaintShell();
  };

  try {
    var meta = beaconAPI("/api/language");
    var code = chooseLanguage(meta);
    var file = beaconAPI("/api/language/" + encodeURIComponent(code));
    messages = (file && file.messages) || {};
    var boot = beaconAPI("/api/public/bootstrap");
    boot.language = code;
    boot.adminName = boot.admin ? boot.admin.name : "";
    boot.showTemplateSwitch = !boot.disableSwitchTemplate;
    window.BEACON = boot;
    window.LANG = {
      Add: window.beaconT("Add"),
      Edit: window.beaconT("Edit"),
      AlarmRule: window.beaconT("AlarmRule"),
      Notification: window.beaconT("NotificationMethod"),
      Server: window.beaconT("Server"),
      Monitor: window.beaconT("ServicesManagement"),
      Cron: window.beaconT("ScheduledTasks")
    };
    document.documentElement.lang = code;
    document.documentElement.classList.add("beacon-booting");
    var style = document.createElement("style");
    style.textContent = "html.beacon-booting body{visibility:hidden}[hidden]{display:none!important}";
    document.head.appendChild(style);
    applyManifest();
  } catch (err) {
    window.BEACON = window.BEACON || {};
  }

  var origPrompt = window.prompt;
  window.prompt = function (message, value) {
    return origPrompt.call(window, window.beaconTx(message), value);
  };
  var origAlert = window.alert;
  window.alert = function (message) {
    return origAlert.call(window, window.beaconTx(message == null ? "" : String(message)));
  };
  var origSetAttribute = Element.prototype.setAttribute;
  Element.prototype.setAttribute = function (name, value) {
    if (typeof value === "string") value = window.beaconTx(value);
    return origSetAttribute.call(this, name, value);
  };

  function patchLate() {
    if (window.jQuery && jQuery.suiAlert && !jQuery.suiAlert.__beacon) {
      var orig = jQuery.suiAlert;
      var wrapped = function (opt) {
        if (opt) {
          if (typeof opt.title === "string") opt.title = window.beaconTx(opt.title);
          if (opt.description != null) opt.description = window.beaconTx(String(opt.description));
        }
        return orig.call(this, opt);
      };
      wrapped.__beacon = true;
      jQuery.suiAlert = wrapped;
    }
    if (typeof window.showConfirm === "function" && !window.showConfirm.__beacon) {
      var origConfirm = window.showConfirm;
      var confirmWrapped = function (title, content, callFn, extData) {
        return origConfirm(window.beaconTx(title), window.beaconTx(content), callFn, extData);
      };
      confirmWrapped.__beacon = true;
      window.showConfirm = confirmWrapped;
    }
    if (typeof window.updateLang === "function") {
      window.updateLang({
        Add: beaconT("Add"),
        Edit: beaconT("Edit"),
        AlarmRule: beaconT("AlarmRule"),
        Notification: beaconT("NotificationMethod"),
        Server: beaconT("Server"),
        Monitor: beaconT("ServicesManagement"),
        Cron: beaconT("ScheduledTasks")
      });
    }
    applyManifest();
    window.beaconApplyI18n(document);
    document.documentElement.classList.remove("beacon-booting");
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", patchLate);
  } else {
    patchLate();
  }

  window.beaconNetwork = function () {
    var match = location.pathname.match(/^\/network\/(\d+)\/?$/);
    return beaconAPI(match ? "/api/front/network/" + match[1] : "/api/front/network");
  };

  window.beaconServicePayload = function () {
    return beaconAPI("/api/front/service");
  };

  window.beaconRenderSemanticServices = function (tbody, cycleBody, cycleWrap) {
    var payload = window.beaconServicePayload();
    renderSemanticRows(tbody, payload.rows || []);
    renderCycleRows(cycleBody, payload.cycle || [], "ui center aligned");
    if (cycleWrap) cycleWrap.hidden = !payload.hasCycle && !(payload.cycle && payload.cycle.length);
  };

  function cell(className, text, labelKey) {
    var td = document.createElement("td");
    td.className = className;
    if (labelKey) td.setAttribute("data-label", beaconT(labelKey));
    td.textContent = text == null ? "" : String(text);
    return td;
  }

  window.beaconRenderCycle = function (tbody, rows, cellClass) {
    renderCycleRows(tbody, rows || [], cellClass || "");
  };

  function renderCycleRows(tbody, rows, cellClass) {
    if (!tbody) return;
    tbody.textContent = "";
    rows.forEach(function (row) {
      var tr = document.createElement("tr");
      [row.id, row.name, row.server, row.from, row.to, row.max, row.min, row.nextCheck, row.usage].forEach(function (value) {
        tr.appendChild(cell(cellClass, value));
      });
      var left = document.createElement("td");
      left.className = cellClass;
      left.style.cssText = "padding: 14px 0px 0px 0px; position: relative;";
      var column = document.createElement("div");
      column.className = "thirteen wide column";
      var progress = document.createElement("div");
      progress.className = "ui progress " + (row.barClass || "");
      progress.style.cssText = " background: rgba(0,0,0,.1); background-color: rgba(0,0,0,.1)!important; height: 25px;";
      var bar = document.createElement("div");
      bar.className = "bar";
      bar.style.cssText = "transition-duration: 300ms; min-width: unset; background-color: rgb(10, 148, 242); width: " + row.leftPercent + "% !important;";
      var small = document.createElement("small");
      small.style.cssText = "position: relative; top: -2em;";
      small.textContent = row.leftText + " / " + row.leftPercent + " %";
      progress.appendChild(bar);
      progress.appendChild(small);
      column.appendChild(progress);
      left.appendChild(column);
      tr.appendChild(left);
      tbody.appendChild(tr);
    });
  }

  window.beaconSSBar = function (name) {
    if (name === "fine") return "success";
    if (name === "offline" || name === "error") return "danger";
    if (name === "warning") return "warning";
    return name || "";
  };

  function dayTip(day, style) {
    if (style === "hotaru") {
      return day.date + ", " + beaconT("AverageLatency") + ":" + day.delay + "ms";
    }
    if (style === "mdui") {
      return day.date + "," + beaconT("Availability") + ":" + day.availability + "%," + beaconT("AverageLatency") + ":" + day.delay + "ms";
    }
    return day.date + "，" + beaconT("Availability") + ":" + day.availability + "%，" + beaconT("AverageLatency") + ":" + day.delay + "ms";
  }

  window.beaconRenderService = function (kind) {
    var payload = window.beaconServicePayload();
    var rows = payload.rows || [];
    if (kind === "mdui") renderMdui(rows);
    else if (kind === "daynight") renderDaynight(rows);
    else renderSemanticRows(document.getElementById("beacon-service-rows"), rows, kind === "hotaru" ? "hotaru" : "");
    var cycle = payload.cycle || [];
    var cycleWrap = document.getElementById("beacon-cycle");
    if (cycleWrap) cycleWrap.hidden = !payload.hasCycle && cycle.length === 0;
    var cycleBody = document.getElementById("beacon-cycle-rows");
    if (!cycleBody) return;
    if (kind === "semantic" || kind === "hotaru") {
      renderCycleRows(cycleBody, cycle, "ui center aligned");
      return;
    }
    if (kind === "server-status") {
      cycleBody.textContent = "";
      cycle.forEach(function (row) {
        var tr = document.createElement("tr");
        [row.id, row.name, row.server, row.from, row.to, row.max, row.min, row.nextCheck, row.usage].forEach(function (value) {
          var td = document.createElement("td");
          td.className = "node-cell center";
          td.textContent = value;
          tr.appendChild(td);
        });
        var left = document.createElement("td");
        left.className = "node-cell center";
        var progress = document.createElement("div");
        progress.className = "progress";
        var bar = document.createElement("div");
        bar.className = "progress-bar progress-bar-" + window.beaconSSBar(row.barClass);
        bar.style.width = row.leftPercent + "%";
        var small = document.createElement("small");
        small.style.cssText = "display: inline-block;width: max-content;";
        small.textContent = row.leftText + " / " + row.leftPercent + " %";
        bar.appendChild(small);
        progress.appendChild(bar);
        left.appendChild(progress);
        tr.appendChild(left);
        cycleBody.appendChild(tr);
      });
      return;
    }
    cycleBody.textContent = "";
    cycle.forEach(function (row) {
      var tr = document.createElement("tr");
      var values = [row.id, row.name, row.server, row.from, row.to, row.max, row.min, row.nextCheck, row.usage];
      if (kind === "daynight") values.push(row.leftText + " / " + row.leftPercent + " %");
      values.forEach(function (value) {
        tr.appendChild(cell(kind === "semantic" || kind === "hotaru" ? "ui center aligned" : "mdui-text-center", value));
      });
      cycleBody.appendChild(tr);
    });
  };

  function renderSemanticRows(tbody, rows, style) {
    if (!tbody) return;
    tbody.textContent = "";
    rows.forEach(function (row) {
      var tr = document.createElement("tr");
      tr.appendChild(cell("ui center aligned", row.name));
      tr.appendChild(cell("ui center aligned", row.totalUptime + "%"));
      var details = document.createElement("td");
      details.className = "ui center aligned";
      (row.days || []).forEach(function (day) {
        var dot = document.createElement("div");
        dot.className = "ui icon button " + day.className;
        dot.setAttribute("data-tooltip", dayTip(day, style));
        details.appendChild(dot);
        details.appendChild(document.createTextNode(" "));
      });
      tr.appendChild(details);
      var status = document.createElement("td");
      status.className = "ui center aligned delay-today";
      var icon = document.createElement("i");
      icon.className = "delay-today " + row.todayClass;
      status.appendChild(icon);
      status.appendChild(document.createTextNode(" " + beaconT(row.todayStatusKey)));
      tr.appendChild(status);
      tbody.appendChild(tr);
    });
  }

  function renderMdui(rows) {
    var tbody = document.getElementById("beacon-service-rows");
    if (!tbody) return;
    tbody.textContent = "";
    rows.forEach(function (row) {
      var tr = document.createElement("tr");
      var name = document.createElement("td");
      name.className = "mdui-text-center";
      var strong = document.createElement("strong");
      strong.textContent = row.name;
      name.appendChild(strong);
      tr.appendChild(name);
      tr.appendChild(cell("mdui-text-center", row.totalUptime + "%"));
      var days = document.createElement("td");
      (row.days || []).forEach(function (day) {
        var icon = document.createElement("i");
        icon.className = "mdui-icon material-icons";
        var tip = dayTip(day, "mdui");
        var percent = typeof day.percent === "number" ? day.percent : (parseFloat(day.availability) || 0);
        if (percent === 0) {
          icon.textContent = "favorite_border";
          icon.setAttribute("mdui-tooltip", "{content: '" + tip.replace(/'/g, "") + "'}");
        } else if (percent >= 95) {
          icon.className += " mdui-text-color-red-a700";
          icon.textContent = "favorite";
          icon.setAttribute("mdui-tooltip", "{position: 'top', content: '" + tip.replace(/'/g, "") + "'}");
        } else if (percent >= 80) {
          icon.className += " mdui-text-color-orange";
          icon.textContent = "favorite";
          icon.setAttribute("mdui-tooltip", "{content: '" + tip.replace(/'/g, "") + "'}");
        } else {
          icon.className += " mdui-text-color-black";
          icon.textContent = "favorite";
          icon.setAttribute("mdui-tooltip", "{content: '" + tip.replace(/'/g, "") + "'}");
        }
        days.appendChild(icon);
        days.appendChild(document.createTextNode(" "));
      });
      tr.appendChild(days);
      var today = document.createElement("td");
      today.className = "mdui-text-center";
      var label = document.createElement("p");
      label.textContent = beaconT(row.todayStatusKey);
      var todayPercent = parseFloat(row.todayPercent) || 0;
      if (todayPercent === 0) {
        var neutral = document.createElement("i");
        neutral.className = "mdui-icon material-icons mdui-text-color-black";
        neutral.textContent = "sentiment_neutral";
        today.appendChild(neutral);
      } else if (todayPercent >= 95) {
        var spinner = document.createElement("div");
        spinner.className = "mdui-spinner mdui-spinner-colorful";
        today.appendChild(spinner);
      } else if (todayPercent >= 80) {
        var mid = document.createElement("i");
        mid.className = "mdui-icon material-icons mdui-text-color-orange";
        mid.textContent = "sentiment_dissatisfied";
        today.appendChild(mid);
      } else {
        var bad = document.createElement("i");
        bad.className = "mdui-icon material-icons mdui-text-color-red-a700";
        bad.textContent = "sentiment_very_dissatisfied";
        today.appendChild(bad);
      }
      today.appendChild(label);
      tr.appendChild(today);
      tbody.appendChild(tr);
    });
  }

  function renderDaynight(rows) {
    var host = document.getElementById("beacon-service-rows");
    if (!host) return;
    host.textContent = "";
    rows.forEach(function (row) {
      var section = document.createElement("section");
      section.className = "monitor-info-container";
      var state = document.createElement("div");
      state.className = "monitor-state";
      var dot = document.createElement("span");
      dot.className = "monitor-state-dot " + (row.todayClass || "");
      var stateText = document.createElement("span");
      stateText.className = "monitor-state-text";
      stateText.textContent = beaconT(row.todayStatusKey);
      state.appendChild(dot);
      state.appendChild(document.createTextNode(" "));
      state.appendChild(stateText);
      var name = document.createElement("div");
      name.className = "monitor-name";
      name.textContent = row.name;
      var uptime = document.createElement("div");
      uptime.className = "monitor-uptime";
      uptime.textContent = row.totalUptime + "%";
      var corners = document.createElement("div");
      corners.className = "corner-container";
      (row.days || []).forEach(function (day) {
        var corner = document.createElement("div");
        corner.className = "corner " + day.className;
        corner.setAttribute("aria-expanded", "false");
        var list = document.createElement("ul");
        list.className = "sub-content";
        [day.date, day.availability + "%", day.delay + "ms"].forEach(function (text) {
          var li = document.createElement("li");
          li.textContent = text;
          list.appendChild(li);
        });
        corner.appendChild(list);
        corners.appendChild(corner);
      });
      section.appendChild(state);
      section.appendChild(name);
      section.appendChild(uptime);
      section.appendChild(corners);
      host.appendChild(section);
    });
  }
})();
