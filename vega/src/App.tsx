import {
  useHideSplashScreenCallback,
  usePreventHideSplashScreen,
  useTVEventHandler,
} from '@amazon-devices/react-native-kepler';
import {WebView} from '@amazon-devices/webview';
import * as React from 'react';
import {useCallback, useEffect, useRef, useState} from 'react';
import {BackHandler, StyleSheet, View} from 'react-native';
import {version} from '../assets/version.json';
import {asksToLeave, factsScript, keyScript, userAgent} from './bridge';
import {readFacts} from './device';
import {KeyHandOn, type RemoteEvent} from './keys';

/** The TV app, built from web/tv/ and put in the package (deploy/vega/package.py). */
const PAGE = {uri: 'file:///pkg/assets/app/index.html'};
const AGENT = userAgent(version);

/**
 * The whole Vega app: one WebView over the whole screen with the TV app in
 * it, and what a page can't do for itself (bridge.ts). The splash screen
 * stays until the page has loaded.
 */
export const App = () => {
  const web = useRef<React.ComponentRef<typeof WebView>>(null);
  const keys = useRef(new KeyHandOn());
  const [facts, setFacts] = useState<string>();
  usePreventHideSplashScreen();
  const hideSplashScreen = useHideSplashScreenCallback();

  useEffect(() => {
    void readFacts().then(read => setFacts(factsScript(read)));
  }, []);

  useTVEventHandler((event: RemoteEvent) => {
    const press = keys.current.take(event);
    if (press) web.current?.injectJavaScript(keyScript(press.key, press.down, press.repeat));
  });

  const onMessage = useCallback((event: {nativeEvent: {data: string}}) => {
    if (asksToLeave(event.nativeEvent.data)) BackHandler.exitApp();
  }, []);

  return (
    <View style={styles.screen}>
      {facts !== undefined && (
        <WebView
          ref={web}
          style={styles.page}
          source={PAGE}
          userAgent={AGENT}
          injectedJavaScriptBeforeContentLoaded={facts}
          onMessage={onMessage}
          onLoad={hideSplashScreen}
          hasTVPreferredFocus
          // The remote's Back goes to the page, which knows what there is to go back to.
          allowSystemKeyEvents
          javaScriptEnabled
          domStorageEnabled
          mediaPlaybackRequiresUserAction={false}
          // Alexa and the remote's own media keys reach the video that plays.
          allowsDefaultMediaControl
          // Pictures and video from a server on plain http.
          mixedContentMode="compatibility"
        />
      )}
    </View>
  );
};

const styles = StyleSheet.create({
  screen: {flex: 1, backgroundColor: '#000000'},
  page: {backgroundColor: '#000000'},
});
