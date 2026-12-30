"use strict";

const pollDelay = 1000; // milliseconds between the end of a request and the next one
const pollTimeout = 10000;
const uploadTimeout = 6 * 60 * 1000; // longer than the server's ReadTimeout of 5 minutes (main.go)

// The first supported type is used. The server knows the format by the file name.
const formats = [
  { type: "audio/webm", fileName: "memo.webm" },
  { type: "audio/mp4", fileName: "memo.mp4" },
  { type: "audio/ogg", fileName: "memo.ogg" },
];

const recordButton = document.getElementById("record");
const stopButton = document.getElementById("stop");
const sendButton = document.getElementById("send");
const message = document.getElementById("message");
const listProblem = document.getElementById("list-problem");
const memoList = document.getElementById("memos");

// ---------- Record and send ----------

let state = "idle"; // idle, starting, recording, stopping, sending or unavailable
let recorder = null;
let recording = null; // { blob, fileName }, kept until it is sent or replaced

function setState(newState, text) {
  state = newState;
  message.textContent = text;
  recordButton.disabled = state !== "idle";
  stopButton.disabled = state !== "recording";
  sendButton.disabled = state !== "idle" || recording === null;
}

function supportedFormat() {
  return formats.find((format) => MediaRecorder.isTypeSupported(format.type));
}

// recordingProblem says why this page cannot record, or returns "".
function recordingProblem() {
  if (!window.isSecureContext) {
    return "Recording works only if the page is opened on localhost, 127.0.0.1 or over HTTPS.";
  }
  if (!navigator.mediaDevices || !window.MediaRecorder) {
    return "This browser cannot record audio.";
  }
  if (!supportedFormat()) {
    return "This browser cannot record in a supported format (WebM, MP4 or Ogg).";
  }
  return "";
}

function microphoneProblem(error) {
  switch (error.name) {
    case "NotAllowedError":
      return "The microphone was refused. Allow it for this page in the browser and try again.";
    case "NotFoundError":
      return "No microphone was found. Connect one and try again.";
    default:
      return "The microphone cannot be used. Another program may be using it.";
  }
}

function turnOff(stream) {
  stream.getTracks().forEach((track) => track.stop());
}

async function startRecording() {
  setState("starting", "Waiting for the microphone.");
  let stream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  } catch (error) {
    setState("idle", microphoneProblem(error));
    return;
  }

  try {
    const parts = [];
    recorder = new MediaRecorder(stream, { mimeType: supportedFormat().type });
    recorder.addEventListener("dataavailable", (event) => parts.push(event.data));
    recorder.addEventListener("stop", () => {
      turnOff(stream);
      keepRecording(parts);
    });
    recorder.start();
  } catch {
    turnOff(stream);
    setState("idle", "The recording could not be started.");
    return;
  }
  recording = null; // a new recording replaces the old one
  setState("recording", "Recording.");
}

function stopRecording() {
  setState("stopping", "Stopping.");
  recorder.stop();
}

// keepRecording runs after Stop, and also if the browser ends the recording
// itself, for example because the microphone was unplugged.
function keepRecording(parts) {
  const stoppedEarly = state === "recording";
  const type = recorder.mimeType; // for example "audio/webm;codecs=opus"
  const format = formats.find((format) => type.startsWith(format.type));
  const blob = new Blob(parts, { type });

  if (!format) {
    setState("idle", "The browser recorded in a format that is not supported.");
    return;
  }
  if (blob.size === 0) {
    setState("idle", "The recording is empty. Please record again.");
    return;
  }
  recording = { blob, fileName: format.fileName };
  setState("idle", (stoppedEarly ? "The recording ended early, the microphone may be gone. " : "Recording ready. ") +
    "Send it, or press Record to replace it.");
}

async function sendRecording() {
  setState("sending", "Sending.");
  const form = new FormData();
  form.append("audio", recording.blob, recording.fileName);

  let response;
  try {
    response = await fetch("/memos", { method: "POST", body: form, signal: AbortSignal.timeout(uploadTimeout) });
  } catch {
    setState("idle", "No answer from the server. The recording is still here. Check the list before you send it " +
      "again: the memo may have arrived, and a second upload is a second memo.");
    return;
  }
  if (!response.ok) {
    setState("idle", `Not sent: ${await serverError(response)}. The recording is still here.`);
    return;
  }
  recording = null;
  setState("idle", "Sent.");
}

// warnBeforeLoss lets the browser ask before a recording is lost that the server
// does not have yet.
function warnBeforeLoss(event) {
  if (["recording", "stopping", "sending"].includes(state) || recording !== null) {
    event.preventDefault();
  }
}

// serverError returns the error text of an answer.
async function serverError(response) {
  try {
    const body = await response.json();
    if (body.error) {
      return body.error;
    }
  } catch {
    // not JSON, so not written by the program
  }
  return `the server answered with code ${response.status}`;
}

// ---------- List ----------

let shownAnswer = null;

async function refreshList() {
  try {
    const response = await fetch("/memos", { cache: "no-store", signal: AbortSignal.timeout(pollTimeout) });
    if (response.ok) {
      showList(await response.text());
      listProblem.textContent = "";
    } else {
      listProblem.textContent = `The list cannot be refreshed: ${await serverError(response)}.`;
    }
  } catch {
    listProblem.textContent = "The server is not reachable. The list may be out of date.";
  }
  setTimeout(refreshList, pollDelay);
}

// showList redraws only after a change, so selected text and links stay usable.
function showList(answer) {
  if (answer === shownAnswer) {
    return;
  }
  const memos = JSON.parse(answer);
  if (memos.length === 0) {
    memoList.replaceChildren(element("li", "", "No memos yet."));
  } else {
    memoList.replaceChildren(...memos.map(memoElement));
  }
  shownAnswer = answer;
}

// element creates an element with plain text. Reports and reasons are not
// trusted, so this is the only way text gets into the list.
function element(tag, className, text) {
  const result = document.createElement(tag);
  result.className = className;
  result.textContent = text;
  return result;
}

function memoElement(memo) {
  const item = element("li", "memo", "");
  item.dataset.status = memo.status;
  item.append(
    element("time", "", new Date(memo.createdAt).toLocaleString()),
    element("span", "status", memo.status),
  );

  const report = memo.report ?? {};
  if (report.customer) {
    item.append(element("p", "", `Customer: ${report.customer}`));
  }
  if (report.contact) {
    item.append(element("p", "", `Contact: ${report.contact}`));
  }
  if (report.summary) {
    item.append(element("p", "text", report.summary));
  }
  if (Array.isArray(report.tasks) && report.tasks.length > 0) {
    const tasks = element("ul", "", "");
    tasks.append(...report.tasks.map(taskElement));
    item.append(element("p", "", "Tasks:"), tasks);
  }
  if (memo.reason) {
    item.append(element("p", "text", `Reason: ${memo.reason}`));
  }
  if (memo.crmLink?.startsWith("https://")) {
    const link = element("a", "", "Open in HubSpot");
    link.href = memo.crmLink;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    const line = element("p", "", "");
    line.append(link);
    item.append(line);
  }
  return item;
}

function taskElement(task) {
  const due = task?.dueDate ? ` (due ${task.dueDate})` : "";
  return element("li", "", `${task?.title ?? ""}${due}`);
}

// ---------- Start ----------

recordButton.addEventListener("click", startRecording);
stopButton.addEventListener("click", stopRecording);
sendButton.addEventListener("click", sendRecording);
window.addEventListener("beforeunload", warnBeforeLoss);

const problem = recordingProblem();
setState(problem ? "unavailable" : "idle", problem);
refreshList();
