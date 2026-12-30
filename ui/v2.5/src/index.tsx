import { ApolloProvider } from "@apollo/client";
import { flushSync } from "react-dom";
import { createRoot } from "react-dom/client";
import { HelmetProvider } from "react-helmet-async";
import { BrowserRouter } from "react-router-dom";
import { App } from "./App";
import { getClient } from "./core/StashService";
import { baseURL, getPlatformURL } from "./core/createClient";
import "./index.scss";
import * as serviceWorker from "./serviceWorker";

const root = createRoot(document.getElementById("root")!);

// commit the initial render synchronously, matching ReactDOM.render, before
// the custom javascript is loaded. Lazy-loaded routes and content that waits on
// queries still mount later, so custom javascript cannot rely on them existing.
flushSync(() => {
  root.render(
    <>
      <link
        rel="stylesheet"
        type="text/css"
        href={getPlatformURL("css").toString()}
      />
      <BrowserRouter basename={baseURL}>
        <ApolloProvider client={getClient()}>
          <HelmetProvider>
            <App />
          </HelmetProvider>
        </ApolloProvider>
      </BrowserRouter>
    </>
  );
});

const script = document.createElement("script");
script.src = getPlatformURL("javascript").toString();
document.body.appendChild(script);

// If you want your app to work offline and load faster, you can change
// unregister() to register() below. Note this comes with some pitfalls.
// Learn more about service workers: http://bit.ly/CRA-PWA
serviceWorker.unregister();
