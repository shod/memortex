// Live updates (contracts/live.md). Each server message becomes an htmx event
// on the body: parts with hx-trigger="brain:<name> from:body" reload.
// A card.created message also becomes the event brain:feed-card on each
// element whose data-project is empty (all projects) or equals the project of
// the card, so a filtered feed reloads only for its own project. The check
// runs here because the htmx config does not allow eval (no event filters).
// The browser reconnects by itself when the stream drops.
// @created-by T020
// @modified-by T029
// @modified-by T017
(function () {
  'use strict';
  if (!window.EventSource || !window.htmx) {
    return;
  }
  var names = [
    'sync.started', 'sync.finished', 'segment.queued', 'card.created',
    'budget.exhausted', 'warning', 'reload', 'daemon'
  ];
  // feedCard triggers brain:feed-card on the parts that show the project.
  function feedCard(data) {
    var project = typeof data.project === 'string' ? data.project : '';
    var parts = document.querySelectorAll('[data-project]');
    Array.prototype.forEach.call(parts, function (el) {
      var want = el.getAttribute('data-project');
      if (want === '' || want === project) {
        window.htmx.trigger(el, 'brain:feed-card', { id: data.id, project: project });
      }
    });
  }
  // addProjectOption (FR-007) adds the project of a new card to each
  // select[name=project] that does not list it, after the first entry
  // "all projects", in sorted order. The text goes in with textContent only.
  // @created-by T017
  function addProjectOption(project) {
    if (typeof project !== 'string' || project === '') {
      return;
    }
    var selects = document.querySelectorAll('select[name=project]');
    Array.prototype.forEach.call(selects, function (select) {
      var options = select.options;
      var at = options.length;
      for (var i = 0; i < options.length; i++) {
        if (options[i].value === project) {
          return;
        }
      }
      for (var j = 1; j < options.length; j++) {
        if (project < options[j].value) {
          at = j;
          break;
        }
      }
      var option = document.createElement('option');
      option.value = project;
      option.textContent = project;
      select.insertBefore(option, options[at] || null);
    });
  }
  var source = new EventSource('/live');
  names.forEach(function (name) {
    source.addEventListener(name, function (event) {
      var data = {};
      try {
        data = JSON.parse(event.data);
      } catch (e) {
        data = {};
      }
      if (data === null || typeof data !== 'object') {
        data = {};
      }
      window.htmx.trigger(document.body, 'brain:' + name, data);
      if (name === 'card.created') {
        feedCard(data);
        addProjectOption(data.project);
      }
    });
  });
})();
