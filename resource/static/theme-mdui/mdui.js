function showConfirm(title, content, callFn, extData) {
  mdui.confirm(content, title,
    function(){
      callFn(extData);
    });
}

function logout(id) {
  $.post("/api/logout", JSON.stringify({ id: id }))
    .done(function (resp) {
      if (resp.code == 200) {
        mdui.snackbar({
          message: 'Logged out',
          timeout: 2000,
          position: 'top',
        });
        window.location.reload();
      } else {
        mdui.snackbar({
          message: 'Logout failed (Error ' + resp.code + '): ' + resp.message,
          timeout: 5000,
          position: 'top',
        });
      }
    })
    .fail(function (err) {
      var msg = (err && err.responseJSON && err.responseJSON.message) || (err && err.responseText) || 'Request failed';
      mdui.snackbar({
        message: 'Logout failed: ' + msg,
        timeout: 5000,
        position: 'top',
      });
    });
}
