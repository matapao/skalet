// Shows what Skalet says about this app, from /.skalet/app.json on its own origin.
const response = await fetch('/.skalet/app.json');
document.getElementById('app').textContent = JSON.stringify(await response.json(), null, 2);
