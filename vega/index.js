import {AppRegistry, LogBox} from 'react-native';
import {App} from './src/App';
import {name} from './app.json';

// Vega's own React Native code logs warnings at every start, which a debug
// build would show in a box over the page. The device's log still has them.
LogBox.ignoreAllLogs();

AppRegistry.registerComponent(name, () => App);
