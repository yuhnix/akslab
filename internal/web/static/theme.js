'use strict';

// Runs before the first paint, so a chosen theme does not flash. Without a choice the page follows the system.
if (localStorage.getItem('theme')) document.documentElement.dataset.theme = localStorage.getItem('theme');
