// Shows the note's payload format, a JSON Schema the app's own front serves beside its pages.
const response = await fetch('/.skalet/spaces/formats/note.json');
document.getElementById('format').textContent = JSON.stringify(await response.json(), null, 2);
