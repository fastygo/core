import { mount } from "svelte";
import App from "./App.svelte";
import "./styles/tokens.css";
import "./styles/app.css";
import "./styles/composed.css";
import { watchEditorYIcons } from "./lib/editory-icons";

export default mount(App, { target: document.getElementById("app")! });

watchEditorYIcons();
